package inspect

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/security/blocklist"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/uozi-tech/cosy"
	cosyModel "github.com/uozi-tech/cosy/model"
	"gorm.io/driver/sqlite"
)

func setupBlocks(t *testing.T) {
	t.Helper()
	cosyModel.ClearCollection()
	cosy.RegisterModels(model.InspectBlock{}, model.InspectException{}, model.BlocklistSource{})
	db := cosy.InitDB(sqlite.Open(filepath.Join(t.TempDir(), "blocks.db")))
	model.Use(db)
	query.SetDefault(db)
	t.Cleanup(func() {
		model.Use(nil)
		// Windows cannot remove the temporary directory while the file is open.
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
}

func TestAddBlockNormalizesAndRefuses(t *testing.T) {
	setupBlocks(t)
	ctx := context.Background()
	now := time.Now()

	block, err := AddBlock(ctx, BlockRequest{CIDR: " 203.0.113.7/24 ", Reason: "scan"}, now)
	require.NoError(t, err)
	assert.Equal(t, "203.0.113.0/24", block.CIDR)
	assert.Equal(t, model.InspectBlockManual, block.Origin)
	assert.Nil(t, block.ExpiresAt)

	single, err := AddBlock(ctx, BlockRequest{CIDR: "::ffff:198.51.100.9"}, now)
	require.NoError(t, err)
	assert.Equal(t, "198.51.100.9", single.CIDR)

	for cidr, want := range map[string]error{
		"not-an-ip":      ErrBadNetwork,
		"0.0.0.0/0":      ErrBadNetwork,
		"127.0.0.1":      ErrBlocksLoopback,
		"120.0.0.0/4":    ErrBlocksLoopback,
		"::1":            ErrBlocksLoopback,
		"192.0.2.0/24":   ErrBlocksSelf,
		"fe80::1%eth0":   ErrBadNetwork,
		"2001:db8::/129": ErrBadNetwork,
	} {
		_, err := AddBlock(ctx, BlockRequest{CIDR: cidr, Requester: "192.0.2.10"}, now)
		assert.ErrorIs(t, err, want, cidr)
	}
}

func TestAddBlockMergesActiveBlocks(t *testing.T) {
	setupBlocks(t)
	ctx := context.Background()
	now := time.Now()

	first, err := AddBlock(ctx, BlockRequest{CIDR: "203.0.113.7", Origin: model.InspectBlockAuto, Rule: "sqli", Duration: time.Hour}, now)
	require.NoError(t, err)

	// A shorter block keeps the later end, a longer one moves it.
	again, err := AddBlock(ctx, BlockRequest{CIDR: "203.0.113.7", Origin: model.InspectBlockAuto, Duration: time.Minute}, now)
	require.NoError(t, err)
	assert.Equal(t, first.ID, again.ID)
	assert.WithinDuration(t, now.Add(time.Hour), *again.ExpiresAt, time.Second)

	// A manual block without an end makes it permanent and manual.
	manual, err := AddBlock(ctx, BlockRequest{CIDR: "203.0.113.7", By: "admin"}, now)
	require.NoError(t, err)
	assert.Equal(t, first.ID, manual.ID)
	assert.Nil(t, manual.ExpiresAt)
	assert.Equal(t, model.InspectBlockManual, manual.Origin)
	assert.Equal(t, "admin", manual.CreatedBy)

	count, err := query.InspectBlock.Count()
	require.NoError(t, err)
	assert.EqualValues(t, 1, count)
}

func TestActiveBlocksAndFetch(t *testing.T) {
	setupBlocks(t)
	ctx := context.Background()
	now := time.Now()

	expired := now.Add(-time.Minute)
	require.NoError(t, query.InspectBlock.Create(&model.InspectBlock{CIDR: "198.51.100.1", ExpiresAt: &expired}))
	_, err := AddBlock(ctx, BlockRequest{CIDR: "198.51.100.2", Duration: 10 * time.Minute}, now)
	require.NoError(t, err)
	kept, err := AddBlock(ctx, BlockRequest{CIDR: "2001:db8::/32", Reason: "abuse"}, now)
	require.NoError(t, err)

	blocks, err := ActiveBlocks(ctx, now)
	require.NoError(t, err)
	require.Len(t, blocks, 2)
	assert.True(t, IsBlocked(blocks, "198.51.100.2"))
	assert.True(t, IsBlocked(blocks, "2001:db8::42"))
	assert.False(t, IsBlocked(blocks, "198.51.100.1"))
	assert.False(t, IsBlocked(blocks, "bogus"))

	result, err := blockSource{}.Fetch(ctx, "", nil)
	require.NoError(t, err)
	assert.ElementsMatch(t, []blocklist.Entry{
		{CIDR: "198.51.100.2"},
		{CIDR: "2001:db8::/32", Reason: "abuse"},
	}, result.Entries)
	// The source comes back when the timed block ends.
	assert.InDelta(t, 600, result.TTLSeconds, 5)

	require.NoError(t, RemoveBlock(ctx, kept.ID))
	blocks, err = ActiveBlocks(ctx, now)
	require.NoError(t, err)
	assert.Len(t, blocks, 1)
}

func TestResultTTLHasAFloor(t *testing.T) {
	now := time.Now()
	soon := now.Add(time.Second)
	result, err := resultOf([]*model.InspectBlock{{CIDR: "198.51.100.2", ExpiresAt: &soon}}, nil, now)
	require.NoError(t, err)
	assert.Equal(t, minBlockTTL, result.TTLSeconds)
	result, err = resultOf([]*model.InspectBlock{{CIDR: "198.51.100.2"}}, nil, now)
	require.NoError(t, err)
	assert.Zero(t, result.TTLSeconds)
}

func TestBlockKindIsRegistered(t *testing.T) {
	kind, ok := blocklist.KindOf(BlocklistKind)
	require.True(t, ok)
	assert.Positive(t, kind.RefreshSeconds)
}

func TestPurgeExpiredBlocks(t *testing.T) {
	setupBlocks(t)
	ctx := context.Background()
	now := time.Now()

	long, recent := now.Add(-25*time.Hour), now.Add(-time.Hour)
	require.NoError(t, query.InspectBlock.Create(&model.InspectBlock{CIDR: "198.51.100.1", ExpiresAt: &long}))
	require.NoError(t, query.InspectBlock.Create(&model.InspectBlock{CIDR: "198.51.100.2", ExpiresAt: &recent}))
	_, err := AddBlock(ctx, BlockRequest{CIDR: "198.51.100.3"}, now)
	require.NoError(t, err)

	n, err := PurgeExpiredBlocks(ctx, now)
	require.NoError(t, err)
	assert.EqualValues(t, 1, n)
	var cidrs []string
	require.NoError(t, model.UseDB().Unscoped().Model(&model.InspectBlock{}).Order("cidr").Pluck("cidr", &cidrs).Error)
	// A block that ended within the day stays listed; one without an end stays.
	assert.Equal(t, []string{"198.51.100.2", "198.51.100.3"}, cidrs)
}
