package clustersync

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/0xJacky/Nginx-UI/internal/nginx/textedit"
	"github.com/0xJacky/Nginx-UI/internal/nodeauth"
	"github.com/0xJacky/Nginx-UI/model"
)

type inspectionTarget struct {
	Address string `json:"address"`
	Block   string `json:"block"`
}

func inspectionTargets(content string) ([]inspectionTarget, error) {
	if !strings.Contains(content, "tag=nginx_ui_inspect") {
		return nil, nil
	}
	if strings.Contains(content, "# nginx-ui inspect: inherited, removed with inspection: ") ||
		strings.Contains(content, "# nginx-ui inspect: inherited access_log, removed with inspection") {
		return nil, errors.New("inspect: disable and re-enable inspection after configuring sync nodes")
	}
	roots, err := textedit.Parse(content)
	if err != nil {
		return nil, err
	}
	var targets []inspectionTarget
	var targetErr error
	textedit.Walk(roots, func(st *textedit.Statement) {
		if targetErr != nil || st.Name != "access_log" || len(st.Args) < 2 ||
			!strings.Contains(st.Args[0], "tag=nginx_ui_inspect") {
			return
		}
		block := ""
		switch st.Args[1] {
		case "nginx_ui_inspect":
			block = "http"
		case "nginx_ui_inspect_stream":
			block = "stream"
		default:
			return
		}
		address := ""
		for _, part := range strings.Split(st.Args[0], ",") {
			if value, ok := strings.CutPrefix(part, "syslog:server="); ok {
				address = value
			}
		}
		host, port, err := net.SplitHostPort(address)
		if err != nil || net.ParseIP(host) == nil || !net.ParseIP(host).IsLoopback() || port == "0" {
			targetErr = errors.New("cluster inspection requires a loopback receiver address with a fixed port")
			return
		}
		target := inspectionTarget{Address: address, Block: block}
		for _, existing := range targets {
			if existing == target {
				return
			}
		}
		targets = append(targets, target)
	})
	return targets, targetErr
}

// PrepareInspection ensures a destination has a receiver and format before it
// receives a configuration that refers to them.
func PrepareInspection(ctx context.Context, node *model.Node, content string) error {
	targets, err := inspectionTargets(content)
	if err != nil || len(targets) == 0 {
		return err
	}
	if node == nil {
		return errors.New("inspection destination is unavailable")
	}
	client := nodeauth.NewRestyClient(node).SetBaseURL(node.URL).SetTimeout(15 * time.Second)
	for _, target := range targets {
		resp, err := client.R().SetContext(ctx).SetBody(target).Post("/api/node/inspect/prepare")
		if err != nil {
			return fmt.Errorf("prepare inspection on %s: %w", node.Name, err)
		}
		if resp.StatusCode() != http.StatusOK {
			return fmt.Errorf("prepare inspection on %s: HTTP %d: %s", node.Name, resp.StatusCode(), resp.String())
		}
	}
	return nil
}

func prepareNodeInspection(ctx context.Context, node nodeRef, content string) error {
	return PrepareInspection(ctx, node.node, content)
}
