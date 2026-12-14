// Copyright (c) 2026, WSO2 LLC. (http://www.wso2.com).
//
// WSO2 LLC. licenses this file to you under the Apache License,
// Version 2.0 (the "License"); you may not use this file except
// in compliance with the License.
// You may obtain a copy of the License at
//
// http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing,
// software distributed under the License is distributed on an
// "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY
// KIND, either express or implied.  See the License for the
// specific language governing permissions and limitations
// under the License.

// Package debugserver exposes the runtime debugger over a WebSocket, so a
// client such as `bal debug-tui` can set breakpoints and continue.
//
// Each WebSocket text message carries one JSON message. Client requests:
//
//	{"seq":1,"command":"setBreakpoint","arguments":{"file":"main.bal","line":5}}
//	{"seq":2,"command":"continue"}
//	{"seq":3,"command":"terminate"}
//
// The server answers each request with a response, and sends events:
// stopped (reason "entry" or "breakpoint"), continued and terminated.
package debugserver

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"strconv"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"github.com/ballerina-nutcracker/ballerina/platform/pal"
	"github.com/ballerina-nutcracker/ballerina/runtime"
)

const (
	envDebug     = "BAL_DEBUG"
	envDebugAddr = "BAL_DEBUG_ADDR"
	defaultAddr  = "127.0.0.1:9005"
	path         = "/tui"
)

type request struct {
	Seq       int             `json:"seq"`
	Command   string          `json:"command"`
	Arguments json.RawMessage `json:"arguments,omitempty"`
}

type setBreakpointArgs struct {
	File string `json:"file"`
	Line int    `json:"line"`
}

type response struct {
	Type       string `json:"type"`
	RequestSeq int    `json:"request_seq"`
	Command    string `json:"command"`
	Success    bool   `json:"success"`
	Message    string `json:"message,omitempty"`
}

type event struct {
	Type  string `json:"type"`
	Event string `json:"event"`
	Body  any    `json:"body,omitempty"`
}

type stoppedBody struct {
	Reason   string `json:"reason"`
	ThreadID uint64 `json:"threadId,omitempty"`
	File     string `json:"file,omitempty"`
	Line     int    `json:"line,omitempty"`
	Function string `json:"function,omitempty"`
}

type terminatedBody struct {
	Reason string `json:"reason"`
}

type server struct {
	dbg *runtime.Debugger

	// started is closed by the first continue (or terminate, or a client
	// disconnect), which lets the program start running.
	started   chan struct{}
	startOnce sync.Once

	// out holds messages for the client. One writer goroutine sends them, so
	// the interpreter never waits on the network.
	mu        sync.Mutex
	out       chan any
	outClosed bool

	writerDone chan struct{}
}

// StartFromEnv starts the debug server when BAL_DEBUG=true and does nothing
// otherwise. It must be called before the first rt.Init. When enabled, it
// blocks until the client sends the first continue, so breakpoints can be
// set before any Ballerina code runs. The returned stop function sends the
// terminated event and shuts the server down.
func StartFromEnv(p pal.Platform, rt *runtime.Runtime) (stop func(), err error) {
	if p.OS.GetEnv(envDebug) != "true" {
		return func() {}, nil
	}
	addr := p.OS.GetEnv(envDebugAddr)
	if addr == "" {
		addr = defaultAddr
	}
	host, portStr, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, fmt.Errorf("invalid %s %q: %w", envDebugAddr, addr, err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil {
		return nil, fmt.Errorf("invalid %s %q: %w", envDebugAddr, addr, err)
	}

	s := &server{
		dbg:        rt.EnableDebugger(),
		started:    make(chan struct{}),
		out:        make(chan any, 1024),
		writerDone: make(chan struct{}),
	}
	s.dbg.SetListener(s.onDebugEvent)

	mux := http.NewServeMux()
	mux.HandleFunc(path, s.handleTUI)
	handle, err := p.HTTP.Listen(pal.ServerConfig{Host: host, Port: port, HTTPVersion: "1.1"}, mux)
	if err != nil {
		return nil, fmt.Errorf("listening on %s: %w", addr, err)
	}
	fmt.Fprintf(os.Stderr, "debugger listening on ws://%s%s\n", addr, path)
	fmt.Fprintln(os.Stderr, "waiting for a debug client to continue...")

	// Queued until a client connects.
	s.send(event{Type: "event", Event: "stopped", Body: stoppedBody{Reason: "entry"}})
	<-s.started

	return func() {
		s.send(event{Type: "event", Event: "terminated", Body: terminatedBody{Reason: "programExited"}})
		s.closeOut()
		select {
		case <-s.writerDone:
		case <-time.After(2 * time.Second): // no client connected
		}
		_ = handle.Close()
	}, nil
}

func (s *server) handleTUI(w http.ResponseWriter, r *http.Request) {
	conn, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
	if err != nil {
		return // Upgrade has already replied with an HTTP error
	}
	go s.writeLoop(conn)
	s.readLoop(conn)
	// The client terminated or disconnected: let the program run freely.
	s.start()
	s.dbg.Detach()
}

func (s *server) writeLoop(conn *websocket.Conn) {
	defer close(s.writerDone)
	for msg := range s.out {
		if err := conn.WriteJSON(msg); err != nil {
			break
		}
	}
	_ = conn.WriteMessage(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""))
	_ = conn.Close()
}

func (s *server) readLoop(conn *websocket.Conn) {
	for {
		var req request
		if err := conn.ReadJSON(&req); err != nil {
			return
		}
		switch req.Command {
		case "setBreakpoint":
			var args setBreakpointArgs
			if err := json.Unmarshal(req.Arguments, &args); err != nil || args.File == "" || args.Line < 1 {
				s.reply(req, false, "expected arguments {\"file\": string, \"line\": int >= 1}")
				continue
			}
			s.dbg.AddBreakpoint(args.File, args.Line)
			s.reply(req, true, "")
		case "continue":
			s.reply(req, true, "")
			if s.start() {
				s.send(event{Type: "event", Event: "continued"})
			} else {
				s.dbg.Continue() // emits continued through onDebugEvent
			}
		case "terminate":
			s.reply(req, true, "")
			s.send(event{Type: "event", Event: "terminated", Body: terminatedBody{Reason: "debuggerTerminated"}})
			s.closeOut() // the writer flushes, then closes the connection
			return
		default:
			s.reply(req, false, "unknown command "+strconv.Quote(req.Command))
		}
	}
}

// start lets the program begin running. It reports whether this call did so.
func (s *server) start() bool {
	started := false
	s.startOnce.Do(func() {
		close(s.started)
		started = true
	})
	return started
}

// onDebugEvent runs on the strand's goroutine, so it only queues the event.
func (s *server) onDebugEvent(e runtime.DebugEvent) {
	switch e.Kind {
	case runtime.DebugEventStopped:
		s.send(event{Type: "event", Event: "stopped", Body: stoppedBody{
			Reason:   "breakpoint",
			ThreadID: e.Stop.StrandID,
			File:     e.Stop.File,
			Line:     e.Stop.Line,
			Function: e.Stop.Function,
		}})
	case runtime.DebugEventContinued:
		s.send(event{Type: "event", Event: "continued"})
	}
}

func (s *server) reply(req request, success bool, message string) {
	s.send(response{Type: "response", RequestSeq: req.Seq, Command: req.Command, Success: success, Message: message})
}

// send queues msg for the client without blocking. Messages are dropped once
// the output is closed or the queue is full.
func (s *server) send(msg any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.outClosed {
		return
	}
	select {
	case s.out <- msg:
	default:
	}
}

func (s *server) closeOut() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.outClosed {
		s.outClosed = true
		close(s.out)
	}
}
