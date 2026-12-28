package config

import (
	"os"
	"testing"
)

func TestDefaultConnectionTimeoutIsTwoSeconds(t *testing.T) {
	orig := os.Args
	t.Cleanup(func() { os.Args = orig })
	os.Args = []string{"pingpal"}

	input, err := ParseFlagsWithValidation()
	if err != nil {
		t.Fatalf("ParseFlagsWithValidation: %v", err)
	}
	if input.Settings.ConnectionTimeoutS != 2 {
		t.Fatalf("ConnectionTimeoutS = %d, want 2", input.Settings.ConnectionTimeoutS)
	}
}
