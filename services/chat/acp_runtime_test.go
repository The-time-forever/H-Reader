package chat

import (
	"context"
	"errors"
	"testing"

	"hreader/services/acp"
)

func TestACPPromptFailureState(t *testing.T) {
	live := context.Background()
	userStopped, cancel := context.WithCancel(context.Background())
	cancel()
	cases := []struct {
		name    string
		parent  context.Context
		err     error
		unready bool
		retire  bool
	}{
		{"user stop", userStopped, context.Canceled, false, false},
		{"idle timeout", live, context.Canceled, true, true},
		{"total timeout", live, context.DeadlineExceeded, true, true},
		{"closed connection", live, acp.ErrConnectionClosed, true, true},
		{"prompt failure", live, errors.New("synthetic prompt failure"), true, false},
	}
	for _, test := range cases {
		unready, retire := acpPromptFailureState(test.parent, test.err)
		if unready != test.unready || retire != test.retire {
			t.Fatalf("%s: got unready=%v retire=%v, want %v/%v",
				test.name, unready, retire, test.unready, test.retire)
		}
	}
}
