package inspect

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/0xJacky/Nginx-UI/api"
	"github.com/0xJacky/Nginx-UI/internal/inspect"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
	"github.com/gin-gonic/gin"
	"github.com/spf13/cast"
	"github.com/uozi-tech/cosy"
	"github.com/uozi-tech/cosy/logger"
)

var (
	ErrBadNetwork     = e.New(40003, "not an address or network that can be blocked")
	ErrBlocksSelf     = e.New(40004, "the network contains your own address")
	ErrBlocksLoopback = e.New(40005, "the network contains the loopback address")
	ErrBadCountry     = e.New(40006, "not a two-letter country code")
	ErrNoCountryDB    = e.New(40007, "country blocks need the GeoLite database, download it first")
	ErrExcepted       = e.New(40008, "the address or network is in the exceptions")
)

// maxBlockMinutes bounds a timed block to a year; longer ones end then.
const maxBlockMinutes = 525600

// blockList is the active blocks and whether any blocklist source enforces
// them: a block denies nothing until a source of the inspection kind is
// applied to sites.
type blockList struct {
	Blocks  []*model.InspectBlock `json:"blocks"`
	Sources []uint64              `json:"sources"`
	// CountryDB reports whether countries can be blocked.
	CountryDB bool `json:"country_db"`
	// Exceptions are never blocked.
	Exceptions []*model.InspectException `json:"exceptions"`
}

// ListBlocks returns the active blocks and the sources that serve them.
func ListBlocks(c *gin.Context) {
	ctx := c.Request.Context()
	blocks, err := inspect.ActiveBlocks(ctx, time.Now())
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	q := query.BlocklistSource
	var sources []uint64
	if err := q.WithContext(ctx).Where(q.Kind.Eq(inspect.BlocklistKind), q.Enabled.Is(true)).Pluck(q.ID, &sources); err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	if blocks == nil {
		blocks = []*model.InspectBlock{}
	}
	if sources == nil {
		sources = []uint64{}
	}
	exceptions, err := inspect.Exceptions(ctx)
	if err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	if exceptions == nil {
		exceptions = []*model.InspectException{}
	}
	c.JSON(http.StatusOK, blockList{Blocks: blocks, Sources: sources, CountryDB: inspect.CountryDBAvailable(), Exceptions: exceptions})
}

type addExceptionRequest struct {
	CIDR   string `json:"cidr" binding:"required"`
	Reason string `json:"reason" binding:"max=255"`
}

// addExceptionResponse is the exception and the number of blocks inside it
// that were removed.
type addExceptionResponse struct {
	Exception *model.InspectException `json:"exception"`
	Removed   int                     `json:"removed"`
}

// AddException stores an exception, then writes the sources at once.
func AddException(c *gin.Context) {
	var req addExceptionRequest
	if !cosy.BindAndValid(c, &req) {
		return
	}
	by := ""
	if user := api.CurrentUser(c); user != nil {
		by = user.Name
	}
	exception, removed, err := inspect.AddException(c.Request.Context(), inspect.ExceptionRequest{CIDR: req.CIDR, Reason: req.Reason, By: by}, time.Now())
	if err != nil {
		cosy.ErrHandler(c, blockError(err))
		return
	}
	refresh(c)
	c.JSON(http.StatusOK, addExceptionResponse{Exception: exception, Removed: removed})
}

// RemoveException deletes an exception, then writes the sources at once.
func RemoveException(c *gin.Context) {
	if err := inspect.RemoveException(c.Request.Context(), cast.ToUint64(c.Param("id"))); err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	refresh(c)
	c.JSON(http.StatusOK, gin.H{"message": "ok"})
}

type addBlockRequest struct {
	// CIDR is an address or network, or empty with Country.
	CIDR string `json:"cidr" binding:"required_without=Country"`
	// Country is a two-letter country code whose networks are blocked.
	Country string `json:"country" binding:"required_without=CIDR"`
	Reason  string `json:"reason" binding:"max=255"`
	// Minutes ends the block after this long; 0 keeps it until removed.
	Minutes int `json:"minutes" binding:"min=0"`
}

// AddBlock blocks an address or network, then writes the sources at once.
func AddBlock(c *gin.Context) {
	var req addBlockRequest
	if !cosy.BindAndValid(c, &req) {
		return
	}
	by := ""
	if user := api.CurrentUser(c); user != nil {
		by = user.Name
	}
	block, err := inspect.AddBlock(c.Request.Context(), inspect.BlockRequest{
		CIDR:      req.CIDR,
		Country:   req.Country,
		Reason:    req.Reason,
		Origin:    model.InspectBlockManual,
		By:        by,
		Duration:  time.Duration(min(req.Minutes, maxBlockMinutes)) * time.Minute,
		Requester: c.ClientIP(),
	}, time.Now())
	if err != nil {
		cosy.ErrHandler(c, blockError(err))
		return
	}
	refresh(c)
	c.JSON(http.StatusOK, block)
}

// RemoveBlock lifts a block, then writes the sources at once.
func RemoveBlock(c *gin.Context) {
	if err := inspect.RemoveBlock(c.Request.Context(), cast.ToUint64(c.Param("id"))); err != nil {
		cosy.ErrHandler(c, err)
		return
	}
	refresh(c)
	c.JSON(http.StatusOK, gin.H{"message": "ok"})
}

// refresh writes the sources. The block is stored either way, and the source
// picks it up at its next refresh, so a failure is only logged. It goes on when
// the client leaves, which must not stop a reload of nginx halfway.
func refresh(c *gin.Context) {
	if err := inspect.RefreshSources(context.WithoutCancel(c.Request.Context())); err != nil {
		logger.Warn("inspect: refresh blocklist sources:", err)
	}
}

func blockError(err error) error {
	switch {
	case errors.Is(err, inspect.ErrBadNetwork):
		return ErrBadNetwork
	case errors.Is(err, inspect.ErrBlocksSelf):
		return ErrBlocksSelf
	case errors.Is(err, inspect.ErrBlocksLoopback):
		return ErrBlocksLoopback
	case errors.Is(err, inspect.ErrBadCountry):
		return ErrBadCountry
	case errors.Is(err, inspect.ErrNoCountryDB):
		return ErrNoCountryDB
	case errors.Is(err, inspect.ErrExcepted):
		return ErrExcepted
	}
	return err
}
