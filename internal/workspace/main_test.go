package workspace

import (
	"os"
	"testing"

	"agent-watch/internal/testenv"
)

func TestMain(m *testing.M) { os.Exit(testenv.RunIsolated(m)) }
