package config

// ApplyState says what became of a saved site or stream in the running Nginx.
// The save endpoints report it, so the node that replicated a file learns
// whether the change is live there or only stored.
type ApplyState string

const (
	// ApplyStateApplied means Nginx was reloaded with the saved file.
	ApplyStateApplied ApplyState = "applied"
	// ApplyStateReloadPending means the file is stored and passed the
	// configuration test, while Nginx keeps running the previous one.
	ApplyStateReloadPending ApplyState = "reload_pending"
	// ApplyStateNotEnabled means Nginx on this node does not load the file: it
	// is not enabled here, or its namespace only deploys to other nodes.
	ApplyStateNotEnabled ApplyState = "not_enabled"
)
