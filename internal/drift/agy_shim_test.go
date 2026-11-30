package drift

import (
	"strings"
	"testing"
	"time"
)

// An agy found as a .cmd shim can never judge (Leeway's own --settings JSON has quotes): the line says so, and does
// not send the user to the temporary folder. A native agy passes as before.
func TestAgyShimSaysTheCause(t *testing.T) {
	args := AgyArgs("gemini-4-neon-high", time.Minute)
	if checkShimArgs(`C:/x/agy.cmd`, args) == nil { // why a shim can never judge: Leeway's own arguments
		t.Fatal("the agy arguments pass a batch shim; the shim refusal says the wrong cause")
	}
	err := agyShimArgs(`C:/Users/x/AppData/Roaming/npm/agy.cmd`)
	if err == nil || !strings.Contains(err.Error(), "batch shim (agy.cmd)") || strings.Contains(err.Error(), "temporary folder") {
		t.Fatalf("shim: %v", err)
	}
	if err := agyShimArgs(`C:/x/agy.exe`); err != nil {
		t.Fatalf("native: %v", err)
	}
}
