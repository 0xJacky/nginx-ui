// Package certreplace points sites and streams at another certificate from the
// certificate list, several in one step.
package certreplace

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/config"
	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/0xJacky/Nginx-UI/internal/site"
	"github.com/0xJacky/Nginx-UI/internal/stream"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/uozi-tech/cosy/logger"
)

// maxConfigFileBytes bounds one site or stream file.
const maxConfigFileBytes = 16 << 20

// PairState says whether a certificate can be replaced.
type PairState string

const (
	PairReady   PairState = "ready"
	PairCurrent PairState = "current"
	PairBlocked PairState = "blocked"
)

// Reason says why a certificate, or every certificate of a file, cannot be
// replaced here.
type Reason string

const (
	// ReasonInclude: the certificate or its key is set in an included file,
	// which other files may share.
	ReasonInclude Reason = "include"
	// ReasonVariable: a path is built from variables.
	ReasonVariable Reason = "variable"
	// ReasonNotAFile: a value is not a file path, such as "data:" or "engine:".
	ReasonNotAFile Reason = "not_a_file"
	// ReasonMissingKey: the server block has no key for the certificate.
	ReasonMissingKey Reason = "missing_key"
	// ReasonOutsideServer: the certificate is set outside a server block, so
	// it also applies to other sites.
	ReasonOutsideServer Reason = "outside_server"
	// ReasonKeyAlgorithm: the server block keeps another certificate with the
	// key algorithm of the new one. Nginx would serve only one of the two.
	ReasonKeyAlgorithm Reason = "key_algorithm"
	// ReasonUnknownKey: the server block keeps another certificate whose key
	// algorithm cannot be read, so it may be the one of the new certificate.
	ReasonUnknownKey Reason = "unknown_key"

	// ReasonMaintenance: the page served in maintenance mode has its own copy
	// of the certificate directives.
	ReasonMaintenance Reason = "maintenance"
	// ReasonIngress: an ingress generates the site.
	ReasonIngress Reason = "ingress"
	// ReasonEnabledCopy: Nginx loads a copy of the file instead of a link.
	ReasonEnabledCopy Reason = "enabled_copy"
	// ReasonUnreadable: the file cannot be read or parsed.
	ReasonUnreadable Reason = "unreadable"
)

// Pair is a certificate a site or stream loads now, with its key.
type Pair struct {
	// ID identifies the pair within its file for one Revision.
	ID int `json:"id"`
	// Server numbers the server blocks of the file, -1 outside of them.
	Server      int      `json:"server"`
	ServerNames []string `json:"server_names"`
	// Certificate and CertificateKey are the values as the file has them.
	Certificate    string `json:"certificate"`
	CertificateKey string `json:"certificate_key"`
	// CertificateID and CertificateName are set for a certificate of the list.
	CertificateID   uint64     `json:"certificate_id,omitempty"`
	CertificateName string     `json:"certificate_name,omitempty"`
	KeyAlgorithm    string     `json:"key_algorithm,omitempty"`
	NotAfter        *time.Time `json:"not_after,omitempty"`
	State           PairState  `json:"state"`
	Reason          Reason     `json:"reason,omitempty"`
	// UncoveredNames are the server names the new certificate is not valid for.
	UncoveredNames []string `json:"uncovered_names,omitempty"`
	// UncheckedNames are the server names that cannot be compared with it.
	UncheckedNames []string `json:"unchecked_names,omitempty"`
}

// Target is a site or stream that loads at least one certificate.
type Target struct {
	Kind   site.CertificateUsageKind `json:"kind"`
	Name   string                    `json:"name"`
	Status config.Status             `json:"status"`
	// Reason is set when nothing in the file can be replaced.
	Reason Reason `json:"reason,omitempty"`
	// RemoteDeploy is set when only other nodes serve the file.
	RemoteDeploy bool `json:"remote_deploy"`
	// Loaded is set when the Nginx of this node loads the file, whatever name
	// the link to it has and whatever the status says.
	Loaded bool `json:"loaded"`
	// SyncNodes is the number of nodes the file is replicated to.
	SyncNodes int    `json:"sync_nodes"`
	Pairs     []Pair `json:"pairs"`
	// Revision stands for everything the preview shows about the target. A
	// replacement is refused when it is no longer the same.
	Revision string `json:"revision"`
}

// Preview lists what the certificate can replace.
type Preview struct {
	Certificate *Certificate `json:"certificate"`
	Targets     []*Target    `json:"targets"`
}

// inspection is a target with what is needed to rewrite its file.
type inspection struct {
	*Target
	path    string
	content []byte
	pairs   []scannedPair
}

// errNoCertificate is returned for a file without any certificate directive.
var errNoCertificate = errors.New("no certificate directives")

type fileRecord struct {
	remoteDeploy  bool
	remoteEnabled bool
	managedBy     string
	syncNodes     int
}

type certificateRecord struct {
	id   uint64
	name string
}

type leafFacts struct {
	algorithm string
	notAfter  time.Time
}

// inspector inspects files against one certificate and remembers what several
// of them share.
type inspector struct {
	certificate *Certificate
	records     map[string]fileRecord
	known       map[string]certificateRecord
	leaves      map[string]*leafFacts
	// enabled holds the files the links in the enabled directories lead to.
	enabled map[string]bool
	// enabledFiles are the files in those directories that are no symbolic
	// links. One can be a hard link to an available file.
	enabledFiles []os.FileInfo
}

func newInspector(certificate *Certificate) (*inspector, error) {
	i := &inspector{
		certificate: certificate,
		records:     make(map[string]fileRecord),
		known:       make(map[string]certificateRecord),
		leaves:      make(map[string]*leafFacts),
		enabled:     make(map[string]bool),
	}
	for _, dir := range []string{"sites-enabled", "streams-enabled"} {
		if err := i.addEnabled(nginx.GetConfPath(dir)); err != nil {
			return nil, err
		}
	}

	db := model.UseDB()
	var sites []*model.Site
	if err := db.Preload("Namespace").Find(&sites).Error; err != nil {
		return nil, err
	}
	for _, s := range sites {
		record := newFileRecord(s.Namespace, s.SyncNodeIDs, s.RemoteEnabled)
		record.managedBy = s.ManagedBy
		i.records[s.Path] = record
	}
	var streams []*model.Stream
	if err := db.Preload("Namespace").Find(&streams).Error; err != nil {
		return nil, err
	}
	for _, s := range streams {
		i.records[s.Path] = newFileRecord(s.Namespace, s.SyncNodeIDs, s.RemoteEnabled)
	}

	var certs []*model.Cert
	if err := db.Select("id", "name", "ssl_certificate_path").Order("id").Find(&certs).Error; err != nil {
		return nil, err
	}
	for _, c := range certs {
		if path := strings.TrimSpace(c.SSLCertificatePath); path != "" {
			i.known[filepath.Clean(path)] = certificateRecord{id: c.ID, name: c.Name}
		}
	}
	return i, nil
}

// addEnabled records the files an enabled directory loads. Going by the files
// and not by the name of the links finds a site linked under another name, and
// one that a change of its namespace left enabled here.
func (i *inspector) addEnabled(dir string) error {
	entries, err := nginx.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range entries {
		path := filepath.Join(dir, entry.Name())
		// A dangling link loads nothing.
		if file, err := nginx.EvalSymlinks(path); err == nil {
			i.enabled[file] = true
		}
		if info, err := nginx.Lstat(path); err == nil && info.Mode().IsRegular() {
			i.enabledFiles = append(i.enabledFiles, info)
		}
	}
	return nil
}

// isLoaded reports whether the enabled directories lead to the file at path.
func (i *inspector) isLoaded(path string) (bool, error) {
	file, err := nginx.EvalSymlinks(path)
	if err != nil {
		return false, err
	}
	if i.enabled[file] {
		return true, nil
	}
	info, err := nginx.Stat(path)
	if err != nil {
		return false, err
	}
	return slices.ContainsFunc(i.enabledFiles, func(enabled os.FileInfo) bool {
		return os.SameFile(enabled, info)
	}), nil
}

func newFileRecord(namespace *model.Namespace, nodeIDs []uint64, remoteEnabled bool) fileRecord {
	nodes := slices.Clone(nodeIDs)
	if namespace != nil {
		nodes = append(nodes, namespace.SyncNodeIds...)
	}
	slices.Sort(nodes)
	return fileRecord{
		remoteDeploy:  namespace.IsRemoteDeploy(),
		remoteEnabled: remoteEnabled,
		syncNodes:     len(slices.Compact(nodes)),
	}
}

// List returns every site and stream that loads a certificate, with what
// replacing it by the certificate id would do. It changes nothing.
func List(id uint64) (*Preview, error) {
	certificate, err := loadCertificate(id)
	if err != nil {
		return nil, err
	}
	inspector, err := newInspector(certificate)
	if err != nil {
		return nil, err
	}

	preview := &Preview{Certificate: certificate, Targets: make([]*Target, 0)}
	for _, source := range []struct {
		kind site.CertificateUsageKind
		dir  string
	}{
		{site.CertificateUsageSite, "sites-available"},
		{site.CertificateUsageStream, "streams-available"},
	} {
		entries, err := nginx.ReadDir(nginx.GetConfPath(source.dir))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			target, err := inspector.inspect(source.kind, entry.Name())
			if errors.Is(err, errNoCertificate) {
				continue
			}
			if err != nil {
				// It may load a certificate, so the user has to know about it.
				logger.Warnf("Inspecting %s %q for a certificate replacement failed: %v", source.kind, entry.Name(), err)
				if isDirectory(filepath.Join(nginx.GetConfPath(source.dir), entry.Name())) {
					continue
				}
				preview.Targets = append(preview.Targets, &Target{
					Kind: source.kind, Name: entry.Name(), Status: config.StatusDisabled,
					Reason: ReasonUnreadable, Pairs: []Pair{},
				})
				continue
			}
			preview.Targets = append(preview.Targets, target.Target)
		}
	}
	return preview, nil
}

func isDirectory(path string) bool {
	info, err := nginx.Stat(path)
	return err == nil && info.IsDir()
}

// resolveTarget returns the file of a site or stream and the path that enables
// it. A name that is not exactly one file name is refused.
func resolveTarget(kind site.CertificateUsageKind, name string) (available, enabled string, err error) {
	invalid := name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\\\x00")
	switch {
	case invalid:
	case kind == site.CertificateUsageSite:
		if available, err = site.ResolveAvailablePath(name); err == nil {
			enabled, err = site.ResolveEnabledPath(name)
		}
	case kind == site.CertificateUsageStream:
		if available, err = stream.ResolveAvailablePath(name); err == nil {
			enabled, err = stream.ResolveEnabledPath(name)
		}
	default:
		invalid = true
	}
	if err != nil {
		return "", "", err
	}
	// Resolving trims the name, so another spelling could name the same file.
	if invalid || filepath.Base(available) != name {
		return "", "", os.ErrInvalid
	}
	return available, nginx.GetConfSymlinkPath(enabled), nil
}

// inspect reads one site or stream file.
func (i *inspector) inspect(kind site.CertificateUsageKind, name string) (*inspection, error) {
	path, enabledPath, err := resolveTarget(kind, name)
	if err != nil {
		return nil, err
	}
	content, err := nginx.ReadRegularFile(path, maxConfigFileBytes)
	if err != nil {
		return nil, err
	}

	record := i.records[path]
	target := &inspection{
		Target: &Target{
			Kind:         kind,
			Name:         name,
			Status:       config.StatusDisabled,
			RemoteDeploy: record.remoteDeploy,
			SyncNodes:    record.syncNodes,
			Pairs:        make([]Pair, 0),
		},
		path:    path,
		content: content,
	}

	if target.pairs, err = scanPairs(string(content)); err != nil {
		// Only mention a file that may hold a certificate at all.
		if !strings.Contains(string(content), "ssl_certificate") {
			return nil, errNoCertificate
		}
		target.Reason = ReasonUnreadable
	} else if len(target.pairs) == 0 {
		return nil, errNoCertificate
	}
	if target.Loaded, err = i.isLoaded(path); err != nil {
		return nil, err
	}
	if err := i.setStatus(target, record, enabledPath); err != nil {
		return nil, err
	}
	if target.Reason == "" && record.managedBy != "" {
		target.Reason = ReasonIngress
	}
	i.describePairs(target)

	target.Revision, err = i.revision(target)
	return target, err
}

func (i *inspector) setStatus(target *inspection, record fileRecord, enabledPath string) error {
	if record.remoteDeploy {
		// Other nodes serve it, so there is no local link.
		if record.remoteEnabled {
			target.Status = config.StatusEnabled
		}
		return nil
	}

	enabled, err := nginx.Exists(enabledPath)
	if err != nil {
		return err
	}
	if enabled {
		target.Status = config.StatusEnabled
		same, err := sameFile(target.path, enabledPath)
		if err != nil {
			return err
		}
		if !same && target.Reason == "" {
			target.Reason = ReasonEnabledCopy
		}
		return nil
	}

	if target.Kind != site.CertificateUsageSite {
		return nil
	}
	maintenancePath, err := site.ResolveEnabledMaintenancePath(target.Name)
	if err != nil {
		return err
	}
	maintenance, err := nginx.Exists(maintenancePath)
	if err != nil {
		return err
	}
	if maintenance {
		target.Status = config.StatusMaintenance
		if target.Reason == "" {
			target.Reason = ReasonMaintenance
		}
	}
	return nil
}

// sameFile reports whether two paths lead to one file. A target reached over
// SFTP has no file identity, so the resolved paths decide there.
func sameFile(a, b string) (bool, error) {
	resolvedA, err := nginx.EvalSymlinks(a)
	if err != nil {
		return false, err
	}
	resolvedB, err := nginx.EvalSymlinks(b)
	if err != nil {
		return false, err
	}
	if resolvedA == resolvedB {
		return true, nil
	}
	infoA, errA := nginx.Stat(a)
	infoB, errB := nginx.Stat(b)
	return errA == nil && errB == nil && os.SameFile(infoA, infoB), nil
}

func (i *inspector) describePairs(target *inspection) {
	algorithms := make([]string, len(target.pairs))
	for id, scanned := range target.pairs {
		names := scanned.serverNames
		if names == nil {
			names = []string{}
		}
		pair := Pair{
			ID:          id,
			Server:      scanned.server,
			ServerNames: names,
			Certificate: scanned.certificate.value,
			State:       PairReady,
		}
		if scanned.key != nil {
			pair.CertificateKey = scanned.key.value
		}
		if path, ok := resolvePath(pair.Certificate); ok {
			if known, ok := i.known[path]; ok {
				pair.CertificateID, pair.CertificateName = known.id, known.name
			}
			if facts := i.leaf(path); facts != nil {
				algorithms[id] = facts.algorithm
				pair.KeyAlgorithm, pair.NotAfter = facts.algorithm, &facts.notAfter
			}
		}

		if pair.Reason = blockedReason(scanned); pair.Reason != "" {
			pair.State = PairBlocked
		} else if i.isCurrent(scanned) {
			pair.State = PairCurrent
		}
		target.Pairs = append(target.Pairs, pair)
	}

	for id := range target.Pairs {
		pair := &target.Pairs[id]
		if pair.State != PairReady {
			continue
		}
		for other := range target.Pairs {
			if other == id || target.Pairs[other].Server != pair.Server {
				continue
			}
			switch algorithms[other] {
			case i.certificate.KeyAlgorithm:
				pair.State, pair.Reason = PairBlocked, ReasonKeyAlgorithm
			case "":
				if pair.State == PairReady {
					pair.State, pair.Reason = PairBlocked, ReasonUnknownKey
				}
			}
		}
		if pair.State == PairReady {
			pair.UncoveredNames, pair.UncheckedNames = i.certificate.checkNames(pair.ServerNames)
		}
	}
}

func blockedReason(pair scannedPair) Reason {
	switch {
	case pair.certificate.statement == nil, pair.key != nil && pair.key.statement == nil:
		return ReasonInclude
	case pair.server == outsideServer:
		return ReasonOutsideServer
	case pair.key == nil:
		return ReasonMissingKey
	case strings.Contains(pair.certificate.value, "$"), strings.Contains(pair.key.value, "$"):
		return ReasonVariable
	case len(pair.certificate.statement.Args) != 1, len(pair.key.statement.Args) != 1:
		return ReasonNotAFile
	}
	if _, ok := resolvePath(pair.certificate.value); !ok {
		return ReasonNotAFile
	}
	if _, ok := resolvePath(pair.key.value); !ok {
		return ReasonNotAFile
	}
	return ""
}

// isCurrent reports whether the pair loads the new certificate already, also
// through another path of the same files.
func (i *inspector) isCurrent(pair scannedPair) bool {
	return i.isFile(pair.certificate.value, i.certificate.SSLCertificate) &&
		i.isFile(pair.key.value, i.certificate.SSLCertificateKey)
}

func (i *inspector) isFile(value, want string) bool {
	path, ok := resolvePath(value)
	if !ok {
		return false
	}
	if path == want {
		return true
	}
	same, err := sameFile(path, want)
	return err == nil && same
}

func (i *inspector) leaf(path string) *leafFacts {
	if facts, ok := i.leaves[path]; ok {
		return facts
	}
	var facts *leafFacts
	if leaf, err := readLeaf(path); err == nil {
		facts = &leafFacts{algorithm: leaf.PublicKeyAlgorithm.String(), notAfter: leaf.NotAfter}
	}
	i.leaves[path] = facts
	return facts
}

// revision hashes the file, everything the preview says about it and the new
// certificate.
func (i *inspector) revision(target *inspection) (string, error) {
	described, err := json.Marshal(target.Target)
	if err != nil {
		return "", err
	}
	hasher := sha256.New()
	for _, part := range [][]byte{
		target.content, described, []byte(i.certificate.fingerprint),
		[]byte(i.certificate.SSLCertificate), []byte(i.certificate.SSLCertificateKey),
	} {
		sum := sha256.Sum256(part)
		hasher.Write(sum[:])
	}
	return hex.EncodeToString(hasher.Sum(nil)), nil
}
