package launch

import (
	"os"
	"testing"
)

// A developer running go test inside tmux would otherwise turn every "no Rex" test into a tmux one.
func TestMain(m *testing.M) {
	os.Unsetenv("TMUX")
	os.Exit(m.Run())
}
