package pm

import (
	"reflect"
	"strings"
	"testing"
)

func TestResolveElevation(t *testing.T) {
	guiEnv := PrivEnv{HasSudo: true, HasPkexec: true, HasGUI: true}
	if got := ResolveElevation(AuthAuto, guiEnv); got != ElevPkexec {
		t.Fatalf("desktop auto should pick pkexec, got %v", got)
	}
	if got := ResolveElevation(AuthSudo, guiEnv); got != ElevSudoTTY {
		t.Fatalf("explicit sudo preference should pick sudo TTY, got %v", got)
	}

	cachedEnv := PrivEnv{HasSudo: true, HasPkexec: true, HasGUI: true, SudoCached: true}
	if got := ResolveElevation(AuthAuto, cachedEnv); got != ElevSudoCached {
		t.Fatalf("cached sudo ticket should be reused in auto mode, got %v", got)
	}

	askpassEnv := PrivEnv{HasSudo: true, HasPkexec: true, HasGUI: true, HasAskpass: true}
	if got := ResolveElevation(AuthAuto, askpassEnv); got != ElevSudoAskpass {
		t.Fatalf("SUDO_ASKPASS should be preferred in auto mode, got %v", got)
	}

	sshEnv := PrivEnv{HasSudo: true, HasPkexec: true, HasGUI: false}
	if got := ResolveElevation(AuthAuto, sshEnv); got != ElevSudoTTY {
		t.Fatalf("headless/SSH should fall back to sudo TTY, got %v", got)
	}

	rootEnv := PrivEnv{IsRoot: true, HasSudo: true, HasPkexec: true, HasGUI: true}
	if got := ResolveElevation(AuthAuto, rootEnv); got != ElevNone {
		t.Fatalf("root needs no elevation, got %v", got)
	}
}

func TestRewriteForPkexecAndNonInteractiveSudo(t *testing.T) {
	single := []CmdSpec{{Program: "sudo", Args: []string{"nala", "install", "-y", "vim"}}}
	pkSingle := RewriteForPkexec(single)
	wantSingle := []CmdSpec{{Program: "pkexec", Args: []string{"nala", "install", "-y", "vim"}}}
	if !reflect.DeepEqual(pkSingle, wantSingle) {
		t.Fatalf("single pkexec rewrite = %#v, want %#v", pkSingle, wantSingle)
	}

	multi := []CmdSpec{
		{Program: "sudo", Args: []string{"nala", "clean"}},
		{Program: "sudo", Args: []string{"nala", "update"}},
	}
	pkMulti := RewriteForPkexec(multi)
	if len(pkMulti) != 1 || pkMulti[0].Program != "pkexec" || pkMulti[0].Args[0] != "sh" || pkMulti[0].Args[1] != "-c" {
		t.Fatalf("multi pkexec should batch into one sh -c call, got %#v", pkMulti)
	}
	if !strings.Contains(pkMulti[0].Args[2], "'nala' 'clean' && 'nala' 'update'") {
		t.Fatalf("unexpected batched command: %q", pkMulti[0].Args[2])
	}

	ni := WithNonInteractiveSudo(single)
	if ni[0].Program != "sudo" || ni[0].Args[0] != "-n" || ni[0].Args[1] != "nala" {
		t.Fatalf("WithNonInteractiveSudo = %#v", ni)
	}
}
