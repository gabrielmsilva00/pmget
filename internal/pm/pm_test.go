package pm

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
)

type fakeRunner struct {
	available map[string]bool
	isRoot    bool
	handler   func(name string, args []string) (RunResult, error)
	calls     []string
}

func (f *fakeRunner) Run(_ context.Context, name string, args ...string) (RunResult, error) {
	f.calls = append(f.calls, name+" "+strings.Join(args, " "))
	if f.handler != nil {
		return f.handler(name, args)
	}
	return RunResult{}, nil
}

func (f *fakeRunner) LookPath(file string) (string, error) {
	if f.available[file] {
		return "/mock/" + file, nil
	}
	return "", errors.New("not found")
}

func (f *fakeRunner) IsRoot() bool { return f.isRoot }

func TestOSLabel(t *testing.T) {
	cases := []struct {
		goos, distro, interop, proc string
		termux                      bool
		want                        string
	}{
		{"windows", "", "", "", false, "Windows"},
		{"darwin", "", "", "", false, "macOS"},
		{"freebsd", "", "", "", false, "FreeBSD"},
		{"openbsd", "", "", "", false, "OpenBSD"},
		{"linux", "", "", "Linux 6.12", false, "Linux"},
		{"linux", "Ubuntu", "", "", false, "Linux (WSL)"},
		{"linux", "", "", "Linux 6.6.87-microsoft-standard-WSL2", false, "Linux (WSL)"},
		{"android", "", "", "", true, "Android (Termux)"},
		{"linux", "", "", "Linux 5.15", true, "Android (Termux)"},
	}
	for _, tc := range cases {
		if got := osLabelFor(tc.goos, tc.distro, tc.interop, tc.proc, tc.termux); got != tc.want {
			t.Errorf("osLabelFor(%q,%q,%q,%v) = %q, want %q", tc.goos, tc.distro, tc.proc, tc.termux, got, tc.want)
		}
	}
}

func TestTermuxPkgBackend(t *testing.T) {
	r := &fakeRunner{available: map[string]bool{"pkg": true, "apt": true}}
	b, _, err := Resolve("", r, "android")
	if err != nil || b.Name() != "pkg" {
		t.Fatalf("android should prefer pkg, got (%v, %v)", b, err)
	}
	if b.SupportsSudo() {
		t.Fatal("Termux pkg must never use sudo")
	}
	specs, err := b.BuildAction(ActionInstall, []string{"ripgrep"}, true)
	if err != nil || len(specs) != 1 || specs[0].Program != "pkg" {
		t.Fatalf("pkg install specs = %#v, %v", specs, err)
	}
	aptTermux, err := NewByName("apt", r, "android")
	if err != nil || aptTermux.SupportsSudo() {
		t.Fatalf("apt on android/Termux must disable sudo, got %v, %v", aptTermux, err)
	}
}

func TestResolveAndDetectAll(t *testing.T) {
	r := &fakeRunner{available: map[string]bool{"apt": true, "brew": true, "winget": true, "choco": true, "flatpak": true}}
	if b, all, err := Resolve("", r, "linux"); err != nil || b.Name() != "apt" || len(all) != 5 {
		t.Fatalf("linux resolve: got (%v, len=%d, err=%v)", b, len(all), err)
	}
	if b, _, err := Resolve("", r, "darwin"); err != nil || b.Name() != "brew" {
		t.Fatalf("darwin resolve: got (%v, err=%v)", b, err)
	}
	if b, _, err := Resolve("", r, "windows"); err != nil || b.Name() != "winget" {
		t.Fatalf("windows resolve: got (%v, err=%v)", b, err)
	}
	if b, _, err := Resolve("flatpak", r, "linux"); err != nil || b.Name() != "flatpak" {
		t.Fatalf("explicit resolve: got (%v, err=%v)", b, err)
	}
	if _, _, err := Resolve("invalid", r, "linux"); err == nil {
		t.Fatalf("expected error for invalid pm")
	}
}

func TestParseWingetLocalizedUTF8(t *testing.T) {
	table := "Nome       Id      Versão Disponível Origem\r\n" +
		"-------------------------------------------\r\n" +
		"Aplicação  Git.Git 2.50.0 2.55.0     winget\r\n" +
		"Truncated  Pub.Tr… 1.0    2.0        winget\r\n" +
		"1 atualização disponível.\r\n"

	pkgs, _ := ParseWingetTable(table, "packages")
	wantPkgs := []Package{{ID: "Git.Git", Version: "2.50.0", Description: "Aplicação"}}
	if !reflect.DeepEqual(pkgs, wantPkgs) {
		t.Fatalf("winget packages = %#v, want %#v", pkgs, wantPkgs)
	}
	_, inst := ParseWingetTable(table, "installed")
	if inst["Git.Git"] != "2.50.0" || len(inst) != 1 {
		t.Fatalf("winget installed = %#v", inst)
	}
	_, upgr := ParseWingetTable(table, "upgradeable")
	if upgr["Git.Git"] != "2.55.0" || len(upgr) != 1 {
		t.Fatalf("winget upgradeable = %#v", upgr)
	}
}

func TestWingetExitCode20AndActions(t *testing.T) {
	r := &fakeRunner{
		handler: func(name string, args []string) (RunResult, error) {
			return RunResult{ExitCode: 20}, errors.New("exit 20")
		},
	}
	b := &wingetBackend{runner: r}
	inst, err := b.FetchInstalled(context.Background())
	if err != nil || len(inst) != 0 {
		t.Fatalf("winget exit 20 should be empty non-error, got %v, %v", inst, err)
	}
	specs, err := b.BuildAction(ActionInstall, []string{"Git.Git", "Microsoft.PowerShell"}, true)
	if err != nil || len(specs) != 2 || specs[0].Program != "winget" {
		t.Fatalf("winget install specs = %#v, err=%v", specs, err)
	}
}

func TestChocoParsingAndActions(t *testing.T) {
	pkgs, _ := ParseChocoTable("git|2.50.0\r\n7zip|24.0\r\n", "packages")
	if len(pkgs) != 2 || pkgs[0].ID != "git" || pkgs[1].Version != "24.0" {
		t.Fatalf("choco packages = %#v", pkgs)
	}
	_, upgr := ParseChocoTable("git|2.50.0|2.55.0|false\r\nheld|1|2|true\r\n", "upgradeable")
	if len(upgr) != 1 || upgr["git"] != "2.55.0" {
		t.Fatalf("choco upgradeable = %#v", upgr)
	}
	b := &chocoBackend{runner: &fakeRunner{}}
	specs, err := b.BuildAction(ActionUpgrade, []string{"git"}, true)
	if err != nil || len(specs) != 1 || !IsAcceptedExit(specs[0], 3010) {
		t.Fatalf("choco specs = %#v, err=%v", specs, err)
	}
}

func TestScoopParsingAndActions(t *testing.T) {
	r := &fakeRunner{
		handler: func(name string, args []string) (RunResult, error) {
			switch args[0] {
			case "search":
				return RunResult{Stdout: "Name Version Source Binaries\n---- ------- ------ --------\nripgrep 14.1.0 main rg.exe\n"}, nil
			case "list":
				return RunResult{Stdout: "Name Version Source Updated Info\n---- ------- ------ ------- ----\nripgrep 14.0.0 main 2026-01-01\n"}, nil
			case "status":
				return RunResult{Stdout: "Name Installed Latest\n---- --------- ------\nripgrep 14.0.0 14.1.0\n"}, nil
			}
			return RunResult{}, nil
		},
	}
	b := &scoopBackend{runner: r}
	pkgs, err := b.FetchCatalog(context.Background())
	if err != nil || len(pkgs) != 1 || pkgs[0].ID != "ripgrep" {
		t.Fatalf("scoop catalog = %#v, %v", pkgs, err)
	}
	upgr, err := b.FetchUpgradeable(context.Background())
	if err != nil || upgr["ripgrep"] != "14.1.0" {
		t.Fatalf("scoop upgr = %#v, %v", upgr, err)
	}
}

func TestBrewFormulaCaskAndPinned(t *testing.T) {
	r := &fakeRunner{
		handler: func(name string, args []string) (RunResult, error) {
			key := strings.Join(args[:2], ":")
			switch key {
			case "search:--formula":
				return RunResult{Stdout: "wget\nshared\n"}, nil
			case "search:--cask":
				return RunResult{Stdout: "firefox\nshared\n"}, nil
			case "list:--formula":
				return RunResult{Stdout: "wget 1.24 1.25\n"}, nil
			case "list:--cask":
				return RunResult{Stdout: "firefox 140.0\n"}, nil
			case "outdated:--formula":
				return RunResult{Stdout: "wget (1.25) < 1.26\nheld (1.0) < 2.0 [pinned at 1.0]\n"}, nil
			case "outdated:--cask":
				return RunResult{Stdout: "firefox (140.0) != 141.0\n"}, nil
			}
			return RunResult{}, nil
		},
	}
	darwinBrew := &brewBackend{runner: r, goos: "darwin"}
	pkgs, err := darwinBrew.FetchCatalog(context.Background())
	if err != nil || len(pkgs) != 4 {
		t.Fatalf("darwin brew catalog = %#v, %v", pkgs, err)
	}
	upgr, err := darwinBrew.FetchUpgradeable(context.Background())
	if err != nil || upgr["formula:wget"] != "1.26" || upgr["cask:firefox"] != "141.0" || len(upgr) != 2 {
		t.Fatalf("darwin brew upgr = %#v, %v", upgr, err)
	}
	linuxBrew := &brewBackend{runner: r, goos: "linux"}
	pkgsL, _ := linuxBrew.FetchCatalog(context.Background())
	if len(pkgsL) != 2 {
		t.Fatalf("linux brew should exclude casks, got %#v", pkgsL)
	}
}

func TestFlatpakAndSnap(t *testing.T) {
	r := &fakeRunner{
		handler: func(name string, args []string) (RunResult, error) {
			switch name {
			case "flatpak":
				if args[0] == "remote-ls" && len(args) > 1 && args[1] == "--updates" {
					return RunResult{Stdout: "com.discordapp.Discord\t1.0.174\n"}, nil
				}
				if args[0] == "remote-ls" {
					return RunResult{Stdout: "com.discordapp.Discord\t1.0.174\tDiscord\tMessaging client\n"}, nil
				}
				if args[0] == "list" {
					return RunResult{Stdout: "com.discordapp.Discord\t1.0.165\n"}, nil
				}
			case "snap":
				if args[0] == "find" {
					return RunResult{Stdout: "No search term specified.\n\nName Version Publisher Notes Summary\nzed 1.32.0 zed** classic Fast editor\n"}, nil
				}
				if args[0] == "list" {
					return RunResult{Stdout: "Name Version Rev Tracking Publisher Notes\nzed 1.31.0 10 latest/stable zed** classic\n"}, nil
				}
				if args[0] == "refresh" {
					return RunResult{Stdout: "Name Version Rev Size Publisher Notes\nzed 1.32.0 11 50MB zed** classic\n"}, nil
				}
			}
			return RunResult{}, nil
		},
	}

	fp := &flatpakBackend{runner: r}
	fpPkgs, err := fp.FetchCatalog(context.Background())
	if err != nil || len(fpPkgs) != 1 || fpPkgs[0].Description != "Discord — Messaging client" {
		t.Fatalf("flatpak catalog = %#v, %v", fpPkgs, err)
	}
	fpUp, _ := fp.FetchUpgradeable(context.Background())
	if fpUp["com.discordapp.Discord"] != "1.0.174" {
		t.Fatalf("flatpak upgr = %#v", fpUp)
	}

	sp := &snapBackend{runner: r}
	spPkgs, err := sp.FetchCatalog(context.Background())
	if err != nil || len(spPkgs) != 1 || spPkgs[0].ID != "zed" || spPkgs[0].Description != "Fast editor" {
		t.Fatalf("snap catalog = %#v, %v", spPkgs, err)
	}
	spUp, _ := sp.FetchUpgradeable(context.Background())
	if spUp["zed"] != "1.32.0" {
		t.Fatalf("snap upgr = %#v", spUp)
	}
}

func TestLinuxBackendsAndAurNoSudo(t *testing.T) {
	r := &fakeRunner{}
	apt := &aptBackend{name: "apt", runner: r}
	specs, err := apt.BuildAction(ActionInstall, []string{"vim"}, true)
	if err != nil || specs[0].Program != "sudo" || specs[0].Args[0] != "apt" {
		t.Fatalf("apt sudo specs = %#v, %v", specs, err)
	}

	paru := &pacmanBackend{name: "paru", runner: r}
	if paru.SupportsSudo() {
		t.Fatalf("paru must not wrap with external sudo")
	}
	pSpecs, err := paru.BuildAction(ActionInstall, []string{"yay-bin"}, true)
	if err != nil || pSpecs[0].Program != "paru" {
		t.Fatalf("paru must run directly without sudo, got %#v", pSpecs)
	}

	aurPkgs := parseAurSearch("aur/neovim-git 0.11.0-1 (+10 1.2)\n    Vim fork focused on extensibility\n")
	if len(aurPkgs) != 1 || aurPkgs[0].ID != "neovim-git" || !strings.Contains(aurPkgs[0].Description, "[aur]") {
		t.Fatalf("aur parse = %#v", aurPkgs)
	}

	aptPkgs := parseAptCatalog("Package: curl\nVersion: 8.5.0\nDescription: command line tool\n\nPackage: curl\nVersion: 8.5.0\nDescription: dup\n")
	if len(aptPkgs) != 1 || aptPkgs[0].ID != "curl" || aptPkgs[0].Description != "command line tool" {
		t.Fatalf("apt parse = %#v", aptPkgs)
	}

	apkPkgs := parseApkCatalog("busybox-1.36.1-r5 - Size optimized toolbox\n")
	if len(apkPkgs) != 1 || apkPkgs[0].ID != "busybox" || apkPkgs[0].Version != "1.36.1-r5" {
		t.Fatalf("apk parse = %#v", apkPkgs)
	}
}
