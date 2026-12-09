package agent

import (
	"testing"

	"agentnexus/internal/react"
)

func TestTransferTableHandlersImplemented(t *testing.T) {
	handlers := (&Agent{}).handlers(nil)
	for _, transition := range react.TransferTable {
		if _, ok := handlers[transition.Handler]; !ok {
			t.Errorf("transfer table references missing handler %q", transition.Handler)
		}
	}
}
