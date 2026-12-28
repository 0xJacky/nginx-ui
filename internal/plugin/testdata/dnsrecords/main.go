package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type state struct {
	Records map[string]map[string]map[string]any `json:"records"`
	NextID  int                                  `json:"next_id"`
}

type request struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Params struct {
		Config map[string]string `json:"config"`
		Domain string            `json:"domain"`
		ID     string            `json:"id"`
		Type   string            `json:"type"`
		Name   string            `json:"name"`
		Record map[string]any    `json:"record"`
	} `json:"params"`
}

func main() {
	statePath := filepath.Join(os.Getenv("NGINX_UI_PLUGIN_DATA_DIR"), "records.json")
	stored := state{Records: make(map[string]map[string]map[string]any)}
	data, err := os.ReadFile(statePath)
	if err == nil {
		if err := json.Unmarshal(data, &stored); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	} else if !os.IsNotExist(err) {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	scanner := bufio.NewScanner(os.Stdin)
	encoder := json.NewEncoder(os.Stdout)
	for scanner.Scan() {
		var req request
		if err := json.Unmarshal(scanner.Bytes(), &req); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		if req.Method == "plugin.exit" {
			return
		}
		if len(req.ID) == 0 {
			continue
		}
		response := map[string]any{"jsonrpc": "2.0", "id": req.ID}
		switch req.Method {
		case "plugin.initialize":
			response["result"] = map[string]any{"api_version": 1, "capabilities": []string{"dns.records"}, "transports": []string{"stdio"}}
		case "plugin.configure", "plugin.ping", "plugin.shutdown":
			response["result"] = map[string]any{}
		case "dns.records.list", "dns.records.create", "dns.records.update", "dns.records.delete":
			if req.Params.Config["DEMO_API_URL"] == "" {
				response["error"] = map[string]any{"code": -32003, "message": "DEMO_API_URL is required"}
				break
			}
			zone := stored.Records[req.Params.Domain]
			if zone == nil {
				zone = make(map[string]map[string]any)
				stored.Records[req.Params.Domain] = zone
			}
			switch req.Method {
			case "dns.records.list":
				list := make([]map[string]any, 0, len(zone))
				for _, record := range zone {
					name, _ := record["name"].(string)
					if req.Params.Type != "" && req.Params.Type != record["type"] || !strings.Contains(strings.ToLower(name), strings.ToLower(req.Params.Name)) {
						continue
					}
					list = append(list, record)
				}
				response["result"] = map[string]any{"records": list}
			case "dns.records.create", "dns.records.update":
				id := req.Params.ID
				if req.Method == "dns.records.create" {
					stored.NextID++
					id = strconv.Itoa(stored.NextID)
				} else if zone[id] == nil {
					response["error"] = map[string]any{"code": -32000, "message": "record not found"}
					break
				} else {
					for _, field := range []string{"line", "priority", "weight", "proxied"} {
						if req.Params.Record[field] == nil {
							if value, ok := zone[id][field]; ok {
								req.Params.Record[field] = value
							}
						}
					}
				}
				req.Params.Record["id"] = id
				zone[id] = req.Params.Record
				response["result"] = map[string]any{"record": req.Params.Record}
			case "dns.records.delete":
				delete(zone, req.Params.ID)
				response["result"] = map[string]any{}
			}
			if req.Method != "dns.records.list" && response["error"] == nil {
				data, err := json.Marshal(stored)
				if err == nil {
					err = os.WriteFile(statePath, data, 0o600)
				}
				if err != nil {
					delete(response, "result")
					response["error"] = map[string]any{"code": -32000, "message": "failed to save fixture records"}
					fmt.Fprintln(os.Stderr, err)
				}
			}
		default:
			response["error"] = map[string]any{"code": -32601, "message": "method not found"}
		}
		if err := encoder.Encode(response); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
	if err := scanner.Err(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
