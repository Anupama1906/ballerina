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

package exec

import (
	"github.com/ballerina-nutcracker/ballerina/bir"
	"github.com/ballerina-nutcracker/ballerina/runtime/extern"
)

// DebugHook is called by the interpreter before every instruction and
// terminator while a debugger is attached.
type DebugHook interface {
	// ShouldStop reports whether execution must stop at loc. It runs on the
	// hot path of every strand, so it must be cheap and must not block.
	ShouldStop(loc *bir.Location) bool
	// Stop blocks the calling strand until the debugger resumes it.
	Stop(strandID uint64, functionKey string, loc bir.Location)
}

var (
	debugHook DebugHook
	// debugEnabled selects the debug execution loops in executeFunction. It is
	// written once by SetDebugHook before any strand starts and only read
	// afterwards, so it needs no synchronisation.
	debugEnabled bool
)

// SetDebugHook installs the debug hook. It must be called before any
// Ballerina code runs. Without a hook, the interpreter runs the normal loops,
// which contain no debug checks.
func SetDebugHook(h DebugHook) {
	debugHook = h
	debugEnabled = h != nil
}

func debugCheckpoint(ctx *extern.Context, pos bir.Location) {
	cs := getCallStack(ctx)
	cs.SetCurrentLocation(pos)
	if debugHook.ShouldStop(&pos) {
		debugHook.Stop(ctx.StrandID, cs.top().FunctionKey(), pos)
	}
}

// The functions below mirror the loops in executor.go, with
// debugCheckpoint in place of SetCurrentLocation. Keep them in sync.

func executeFunctionWithTrapDebug(ctx *extern.Context, birFunc *bir.BIRFunction, bb *bir.BIRBasicBlock, frame *Frame) {
	currentFrame := frame
	for {
		curBBNumber := bb.Number
		nextBB, nextFrame, recovered := executeBasicBlockWithTrapDebug(ctx, bb, currentFrame)

		if recovered != nil {
			handler := findTrapErrorEntry(birFunc, curBBNumber)
			if handler == nil {
				panic(recovered)
			}
			unwindCallStackToFrame(ctx, frame)
			errVal := panicValueToErrorValue(recovered)
			currentFrame = setRecoveredError(ctx, handler.ErrorOp, nextFrame, errVal)
			bb = &birFunc.BasicBlocks[handler.Target]
			continue
		}

		bb = nextBB
		currentFrame = nextFrame
		if bb == nil {
			break
		}
	}
}

func executeFunctionNoTrapDebug(ctx *extern.Context, bb *bir.BIRBasicBlock, frame *Frame) {
	currentFrame := frame
	for {
		var nextBB *bir.BIRBasicBlock
		nextBB, currentFrame = executeBasicBlockDebug(ctx, bb, currentFrame)
		bb = nextBB
		if bb == nil {
			break
		}
	}
}

func executeBasicBlockWithTrapDebug(ctx *extern.Context, bb *bir.BIRBasicBlock, currentFrame *Frame) (nextBB *bir.BIRBasicBlock, nextFrame *Frame, recovered any) {
	defer func() {
		if r := recover(); r != nil {
			nextFrame = currentFrame
			recovered = r
		}
	}()
	for _, inst := range bb.Instructions {
		debugCheckpoint(ctx, inst.GetPos())
		currentFrame = execInstruction(ctx, inst, currentFrame)
	}
	debugCheckpoint(ctx, bb.Terminator.GetPos())
	return execTerminator(ctx, bb.Terminator, currentFrame), currentFrame, nil
}

func executeBasicBlockDebug(ctx *extern.Context, bb *bir.BIRBasicBlock, currentFrame *Frame) (*bir.BIRBasicBlock, *Frame) {
	for _, inst := range bb.Instructions {
		debugCheckpoint(ctx, inst.GetPos())
		currentFrame = execInstruction(ctx, inst, currentFrame)
	}
	debugCheckpoint(ctx, bb.Terminator.GetPos())
	return execTerminator(ctx, bb.Terminator, currentFrame), currentFrame
}
