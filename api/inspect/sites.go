package inspect

import (
	"context"
	"net/http"

	"github.com/0xJacky/Nginx-UI/internal/inspect"
	"github.com/gin-gonic/gin"
	"github.com/uozi-tech/cosy"
)

// applyRequest names the sites or streams to turn inspection on and off for.
type applyRequest struct {
	Add    []string `json:"add" binding:"max=500"`
	Remove []string `json:"remove" binding:"max=500"`
}

// applyResult is the outcome for one file.
type applyResult struct {
	Name    string `json:"name"`
	Action  string `json:"action"`
	Success bool   `json:"success"`
	Error   string `json:"error,omitempty"`
}

func listStates(dir string) gin.HandlerFunc {
	return func(c *gin.Context) {
		states, err := inspect.States(dir)
		if err != nil {
			cosy.ErrHandler(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"data": states})
	}
}

// applyFiles turns inspection on and off one file at a time; each file is
// saved, tested and reloaded on its own, so one broken file does not hold
// back the others.
func applyFiles(apply func(ctx context.Context, name string, enable bool) error) gin.HandlerFunc {
	return func(c *gin.Context) {
		var req applyRequest
		if !cosy.BindAndValid(c, &req) {
			return
		}
		if len(req.Add) == 0 && len(req.Remove) == 0 {
			c.JSON(http.StatusBadRequest, gin.H{"message": "at least one file to add or remove is required"})
			return
		}
		seen := map[string]bool{}
		results := []applyResult{}
		run := func(names []string, enable bool, action string) {
			for _, name := range names {
				if seen[name] {
					continue
				}
				seen[name] = true
				err := apply(c.Request.Context(), name, enable)
				res := applyResult{Name: name, Action: action, Success: err == nil}
				if err != nil {
					res.Error = err.Error()
				}
				results = append(results, res)
			}
		}
		run(req.Add, true, "add")
		run(req.Remove, false, "remove")
		c.JSON(http.StatusOK, gin.H{"results": results})
	}
}
