package stream

import (
	"context"
	"os"

	"github.com/0xJacky/Nginx-UI/internal/config"
	"github.com/0xJacky/Nginx-UI/internal/nginx"
	"github.com/0xJacky/Nginx-UI/model"
	"github.com/0xJacky/Nginx-UI/query"
)

// StreamInfo represents stream information
type Info struct {
	Path       string
	Status     config.Status
	Model      *model.Stream
	FileInfo   os.FileInfo
	RawContent string
	NgxConfig  *nginx.NgxConfig
}

// GetStreamInfo retrieves comprehensive information about a stream. guard is
// asked about the file's content before anything else is done with it, so a
// refused read neither creates a record nor parses the file.
func GetStreamInfo(name string, guard config.ReadGuard) (*Info, error) {
	// Get the absolute path to the stream configuration file
	path, err := ResolveAvailablePath(name)
	if err != nil {
		return nil, err
	}

	fileInfo, err := nginx.Stat(path)
	if os.IsNotExist(err) {
		return nil, ErrStreamNotFound
	}
	if err != nil {
		return nil, err
	}

	rawContent, err := nginx.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if err := guard.Check(path, rawContent); err != nil {
		return nil, err
	}

	// Check if the stream is enabled
	status := config.StatusEnabled
	enabledPath, err := ResolveEnabledPath(name)
	if err != nil {
		return nil, err
	}

	if _, err := nginx.Stat(enabledPath); os.IsNotExist(err) {
		status = config.StatusDisabled
	}

	// Retrieve or create stream model from database
	s := query.Stream
	streamModel, err := s.Where(s.Path.Eq(path)).Preload(s.Namespace).FirstOrCreate()
	if err != nil {
		return nil, err
	}

	// Remote namespaces never create a local symlink, their state lives in the
	// database instead.
	if streamModel.Namespace.IsRemoteDeploy() {
		status = remoteStatus(streamModel.RemoteEnabled)
	}

	info := &Info{
		Path:       path,
		Status:     status,
		Model:      streamModel,
		FileInfo:   fileInfo,
		RawContent: string(rawContent),
	}

	// Parse configuration if not in advanced mode
	if !streamModel.Advanced {
		nginxConfig, err := nginx.ParseNgxConfigContent(path, rawContent)
		if err != nil {
			return nil, err
		}
		info.NgxConfig = nginxConfig
	}

	return info, nil
}

// SaveStreamConfig saves stream configuration with database update
func SaveStreamConfig(ctx context.Context, name, content string, namespaceID uint64, syncNodeIDs []uint64, overwrite bool, postAction string, opts ...MutateOption) error {
	// Get stream from database or create if not exists
	path, err := ResolveAvailablePath(name)
	if err != nil {
		return err
	}

	err = config.ValidateConfigFileWithRestricted(path, content, resolveMutateOptions(opts).allowRestrictedDirectives)
	if err != nil {
		return err
	}

	s := query.Stream
	streamModel, err := s.Where(s.Path.Eq(path)).FirstOrCreate()
	if err != nil {
		return err
	}

	// Update Namespace ID if provided
	if namespaceID > 0 {
		streamModel.NamespaceID = namespaceID
	}

	// Update synchronization node IDs if provided
	if syncNodeIDs != nil {
		streamModel.SyncNodeIDs = syncNodeIDs
	}

	// Save the updated stream model to database
	_, err = s.Where(s.ID.Eq(streamModel.ID)).Updates(streamModel)
	if err != nil {
		return err
	}

	// Save the stream configuration file
	return Save(ctx, name, content, overwrite, syncNodeIDs, postAction, opts...)
}
