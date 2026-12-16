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

package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/gorilla/websocket"
	"github.com/spf13/cobra"

	"github.com/ballerina-nutcracker/ballerina/cli/internal/debugserver"
)

const (
	tuiPrompt = "(bal-dbg) "
	tuiHelp   = `commands:
  break <file>:<line>   (b)  set a breakpoint, e.g. b main.bal:6
  continue              (c)  start, or resume the stopped strands
  terminate             (q)  end the debug session; the program keeps running
  help                  (h)  show this help`
)

var debugTUICmd = createDebugTUICmd()

// createDebugTUICmd creates the hidden 'debug-tui' command, a text client
// for the debug server of a program started with BAL_DEBUG=true.
func createDebugTUICmd() *cobra.Command {
	var addr string

	cmd := &cobra.Command{
		Use:   "debug-tui",
		Short: "Debug a program running with BAL_DEBUG=true from the terminal",
		Long: `	Connect to the debug server of a program built with 'bal build' and
	started with BAL_DEBUG=true, then set breakpoints and continue.`,
		Args:   cobra.NoArgs,
		Hidden: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runDebugTUI(cmd, addr)
		},
	}

	cmd.Flags().StringVar(&addr, "addr", debugserver.DefaultAddr, "address of the debug server (BAL_DEBUG_ADDR)")

	return cmd
}

func runDebugTUI(cmd *cobra.Command, addr string) error {
	url := "ws://" + addr + debugserver.Path
	conn, _, err := websocket.DefaultDialer.Dial(url, nil)
	if err != nil {
		return fmt.Errorf("connecting to %s: %w", url, err)
	}
	defer conn.Close()

	out := cmd.OutOrStdout()
	fmt.Fprintf(out, "connected to %s\n", url)

	// Print messages from the server until it terminates the session.
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			var msg debugserver.ServerMessage
			if err := conn.ReadJSON(&msg); err != nil {
				fmt.Fprintln(out, "■ connection closed")
				return
			}
			text, prompt := formatTUIMessage(msg)
			if text != "" {
				fmt.Fprintln(out, text)
			}
			if msg.Type == debugserver.TypeEvent && msg.Event == debugserver.EventTerminated {
				return
			}
			if prompt {
				fmt.Fprint(out, tuiPrompt)
			}
		}
	}()

	// Read commands on another goroutine, so the loop below can also stop
	// when the server ends the session.
	lines := make(chan string)
	go func() {
		defer close(lines)
		scanner := bufio.NewScanner(cmd.InOrStdin())
		for scanner.Scan() {
			lines <- scanner.Text()
		}
	}()

	seq := 0
	for {
		select {
		case <-done:
			return nil
		case line, ok := <-lines:
			if !ok {
				return nil // end of input
			}
			line = strings.TrimSpace(line)
			switch line {
			case "":
				fmt.Fprint(out, tuiPrompt)
				continue
			case "help", "h":
				fmt.Fprintln(out, tuiHelp)
				fmt.Fprint(out, tuiPrompt)
				continue
			}
			req, err := parseTUICommand(line)
			if err != nil {
				fmt.Fprintln(out, "✗", err)
				fmt.Fprint(out, tuiPrompt)
				continue
			}
			seq++
			req.Seq = seq
			if err := conn.WriteJSON(req); err != nil {
				return fmt.Errorf("sending %s: %w", req.Command, err)
			}
		}
	}
}

// parseTUICommand turns a line typed by the user into a request. The caller
// sets Seq.
func parseTUICommand(line string) (debugserver.Request, error) {
	fields := strings.Fields(line)
	if len(fields) == 0 {
		return debugserver.Request{}, errors.New("empty command")
	}
	switch fields[0] {
	case "break", "b":
		usage := errors.New("usage: break <file>:<line>, e.g. b main.bal:6")
		if len(fields) != 2 {
			return debugserver.Request{}, usage
		}
		i := strings.LastIndex(fields[1], ":")
		if i <= 0 {
			return debugserver.Request{}, usage
		}
		n, err := strconv.Atoi(fields[1][i+1:])
		if err != nil || n < 1 {
			return debugserver.Request{}, usage
		}
		args, err := json.Marshal(debugserver.SetBreakpointArgs{File: fields[1][:i], Line: n})
		if err != nil {
			return debugserver.Request{}, err
		}
		return debugserver.Request{Command: debugserver.CommandSetBreakpoint, Arguments: args}, nil
	case "continue", "c":
		return debugserver.Request{Command: debugserver.CommandContinue}, nil
	case "terminate", "q":
		return debugserver.Request{Command: debugserver.CommandTerminate}, nil
	default:
		return debugserver.Request{}, fmt.Errorf("unknown command %q; type 'help'", fields[0])
	}
}

// formatTUIMessage returns the line to print for a server message, and
// whether to show the prompt after it: only when the user is expected to
// type, so the prompt does not mix with output from a running program.
func formatTUIMessage(msg debugserver.ServerMessage) (text string, prompt bool) {
	switch msg.Type {
	case debugserver.TypeResponse:
		if !msg.Success {
			return fmt.Sprintf("✗ %s: %s", msg.Command, msg.Message), true
		}
		if msg.Command == debugserver.CommandSetBreakpoint {
			return "✓ breakpoint set", true
		}
		return "", false // continue/terminate are reported by their events
	case debugserver.TypeEvent:
		switch msg.Event {
		case debugserver.EventStopped:
			var body debugserver.StoppedBody
			_ = json.Unmarshal(msg.Body, &body)
			if body.Reason == debugserver.ReasonEntry {
				return "⏸ paused at program entry; set breakpoints, then 'continue'", true
			}
			return fmt.Sprintf("⏸ strand %d stopped at %s:%d in %s", body.ThreadID, body.File, body.Line, body.Function), true
		case debugserver.EventContinued:
			return "▶ running", false
		case debugserver.EventTerminated:
			var body debugserver.TerminatedBody
			_ = json.Unmarshal(msg.Body, &body)
			if body.Reason == debugserver.ReasonDebuggerTerminated {
				return "■ debugger terminated; the program continues without breakpoints", false
			}
			return "■ program exited", false
		}
	}
	return fmt.Sprintf("? unexpected message: type=%q event=%q", msg.Type, msg.Event), true
}
