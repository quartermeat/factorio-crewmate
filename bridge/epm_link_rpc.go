package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"path/filepath"
	"slices"

	"github.com/gorilla/websocket"
)

// Attach only to a loaded thread on the owner's existing local daemon.
func epmWake(ctx context.Context, socket, thread, notice string) error {
	d := websocket.Dialer{NetDialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", socket)
	}}
	conn, _, err := d.DialContext(ctx, "ws://localhost/", nil)
	if err != nil {
		return err
	}
	defer conn.Close()
	deadline, _ := ctx.Deadline()
	conn.SetReadDeadline(deadline)
	conn.SetWriteDeadline(deadline)
	id := 0
	rpc := func(method string, params epmMap, result any) error {
		id++
		if err := conn.WriteJSON(epmMap{"id": id, "method": method, "params": params}); err != nil {
			return err
		}
		for {
			var response struct {
				ID     int
				Result json.RawMessage
				Error  *struct{ Code int }
			}
			if err := conn.ReadJSON(&response); err != nil {
				return err
			}
			if response.ID != id {
				continue
			}
			if response.Error != nil {
				return fmt.Errorf("%s RPC error %d", method, response.Error.Code)
			}
			if result != nil {
				return json.Unmarshal(response.Result, result)
			}
			return nil
		}
	}
	if err := rpc("initialize", epmMap{"clientInfo": epmMap{"name": "factorio_owner_chat", "version": version}, "capabilities": epmMap{"experimentalApi": true}}, nil); err != nil {
		return err
	}
	if err := conn.WriteJSON(epmMap{"method": "initialized"}); err != nil {
		return err
	}
	var page struct {
		Data       []string
		NextCursor *string
	}
	for {
		if err := rpc("thread/loaded/list", epmMap{"cursor": page.NextCursor, "limit": 100}, &page); err != nil {
			return err
		}
		if slices.Contains(page.Data, thread) {
			break
		}
		if page.NextCursor == nil {
			return errors.New("coordinator is offline")
		}
	}
	var turns struct{ Data []struct{ ID, Status string } }
	if err := rpc("thread/turns/list", epmMap{"threadId": thread, "limit": 1, "itemsView": "notLoaded", "sortDirection": "desc"}, &turns); err != nil {
		return err
	}
	params := epmMap{"threadId": thread, "input": []epmMap{{"type": "text", "text": notice, "text_elements": []any{}}}}
	if len(turns.Data) > 0 && turns.Data[0].Status == "inProgress" {
		params["expectedTurnId"] = turns.Data[0].ID
		return rpc("turn/steer", params, nil)
	}
	return rpc("turn/start", params, nil)
}

func epmSocket() string {
	return filepath.Join(home(), ".codex/app-server-control/app-server-control.sock")
}
