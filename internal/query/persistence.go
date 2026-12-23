package query

import (
	"fmt"

	"claude-code-go/internal/types"
)

// Called with the engine lock held. History survives model-context compaction.
func (e *QueryEngine) appendMessages(messages ...types.Message) {
	e.mutableMessages = append(e.mutableMessages, messages...)
	e.history = append(e.history, messages...)
	e.persistenceDirty = true
}

func (e *QueryEngine) checkpoint(output chan<- interface{}) bool {
	if e.config.PersistSession == nil || !e.persistenceDirty {
		return true
	}
	e.persistenceDirty = false
	if err := e.config.PersistSession(e.mutableMessages, e.history); err != nil {
		output <- e.createErrorResultMessage("session_save_error", "Failed to save session: "+err.Error(), 0)
		return false
	}
	return true
}

// RecordAppTurn seeds a fresh conversation with a turn executed by an App.
// Later chat messages use the same history without resubmitting the App request.
func (e *QueryEngine) RecordAppTurn(user, answer types.Message) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(e.history) != 0 {
		return fmt.Errorf("App turn requires an empty conversation")
	}
	e.appendMessages(user, answer)
	if e.config.PersistSession == nil {
		return nil
	}
	err := e.config.PersistSession(e.mutableMessages, e.history)
	e.persistenceDirty = err != nil
	return err
}
