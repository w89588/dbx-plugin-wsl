package wslc

import (
	"context"
	"encoding/json"
	"net"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/w89588/dbx-plugin-wsl/internal/apperr"
	"github.com/w89588/dbx-plugin-wsl/internal/parse"
)

type connectionInfo struct {
	Kind          string `json:"kind"`
	Host          string `json:"host"`
	Port          int    `json:"port"`
	ContainerPort int    `json:"containerPort"`
	Username      string `json:"username,omitempty"`
	Database      string `json:"database,omitempty"`
}
type portBinding struct {
	HostIP   string
	HostPort json.Number
}
type publishedPorts map[string][]portBinding
type dbInspection struct {
	ID     string
	Config struct {
		Image string
		Env   []string
	}
	State struct {
		Running bool
		Health  struct{ Status string }
	}
	Ports           json.RawMessage
	NetworkSettings struct{ Ports json.RawMessage }
	HostConfig      struct{ PortBindings json.RawMessage }
}

var listBinding = regexp.MustCompile(`^(.*):([0-9]+)->([0-9]+)/tcp$`)

func dbConnections(v dbInspection, published string) []connectionInfo {
	rows := []connectionInfo{}
	image := strings.SplitN(strings.SplitN(path.Base(v.Config.Image), "@", 2)[0], ":", 2)[0]
	if image != "postgres" && image != "redis" {
		return rows
	}
	var user, db string
	if image == "postgres" {
		for _, item := range v.Config.Env {
			key, value, ok := strings.Cut(item, "=")
			if !ok {
				continue
			}
			switch key {
			case "POSTGRES_USER":
				user = value
			case "POSTGRES_DB":
				db = value
			}
		}
	}
	seen := map[connectionInfo]bool{}
	add := func(host, hostPort, inner string) {
		port, err := strconv.Atoi(hostPort)
		if err != nil || port < 1 || port > 65535 {
			return
		}
		container, err := strconv.Atoi(inner)
		if err != nil || container < 1 || container > 65535 {
			return
		}
		if image == "postgres" && container != 5432 || image == "redis" && container != 6379 {
			return
		}
		host = strings.Trim(host, "[]")
		switch host {
		case "0.0.0.0", "":
			host = "127.0.0.1"
		case "::":
			host = "::1"
		}
		if net.ParseIP(host) == nil {
			return
		}
		row := connectionInfo{image, host, port, container, user, db}
		if !seen[row] {
			seen[row] = true
			rows = append(rows, row)
		}
	}
	for _, raw := range []json.RawMessage{v.NetworkSettings.Ports, v.Ports, v.HostConfig.PortBindings} {
		var ports publishedPorts
		if json.Unmarshal(raw, &ports) != nil {
			continue
		}
		for inner, bindings := range ports {
			if !strings.HasSuffix(inner, "/tcp") {
				continue
			}
			for _, b := range bindings {
				add(b.HostIP, b.HostPort.String(), strings.TrimSuffix(inner, "/tcp"))
			}
		}
		if len(rows) > 0 {
			break
		}
	}
	if len(rows) == 0 {
		for _, part := range strings.Split(published, ",") {
			if m := listBinding.FindStringSubmatch(strings.TrimSpace(part)); m != nil {
				add(m[1], m[2], m[3])
			}
		}
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Host == rows[j].Host {
			return rows[i].Port < rows[j].Port
		}
		return rows[i].Host < rows[j].Host
	})
	return rows
}

// Return only selected public fields, even when inspect produces malformed JSON.
func (s *Service) Connections(ctx context.Context, identifier string) (any, *apperr.Error) {
	id, e := requireID(identifier)
	if e != nil {
		return nil, e
	}
	r, e := s.run(ctx, 30*time.Second, "inspect", "--type", "container", "--format", "json", id)
	if e != nil || r.ExitCode != 0 {
		return nil, apperr.ProcessFailed("无法读取容器连接信息", "请刷新容器列表", "")
	}
	raw, err := parse.FirstJSONValue([]byte(r.Stdout))
	var v dbInspection
	if err != nil || json.Unmarshal(raw, &v) != nil {
		return nil, apperr.Internal("无法解析容器连接信息", "")
	}
	rows := dbConnections(v, "")
	if len(rows) == 0 && v.ID != "" {
		if listing, e := s.ContainersList(ctx, ListParams{}); e == nil {
			for _, c := range listing.(map[string]any)["containers"].([]parse.Container) {
				if c.ID == v.ID {
					rows = dbConnections(v, c.Ports)
					break
				}
			}
		}
	}
	return map[string]any{"running": v.State.Running, "health": v.State.Health.Status, "connections": rows}, nil
}
