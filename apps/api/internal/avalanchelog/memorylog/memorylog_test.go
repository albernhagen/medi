package memorylog_test

import (
	"testing"

	"medi/internal/avalanchelog"
	"medi/internal/avalanchelog/avalanchelogtest"
	"medi/internal/avalanchelog/memorylog"
)

func TestStore_Contract(t *testing.T) {
	avalanchelogtest.RunStoreContract(t, func(*testing.T) avalanchelog.Store { return memorylog.New() })
}
