package main

import (
	"bytes"
	"context"
	"errors"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"homelab-agent/internal/config"
)

func saveRouterBudgetGlobals(t *testing.T) {
	t.Helper()
	origInstalled := installedRouter
	origDataDir := routerDataDir
	origGOOS := routerGOOS
	origExecutable := routerExecutable
	origBudgetDir := routerCgroupBudgetDir
	origMounted := routerMountedPathsFn
	origEnter := routerEnterBudgetFn
	origMaxProcs := routerSetMaxProcs
	origSite := activeSite()

	t.Cleanup(func() {
		installedRouter = origInstalled
		routerDataDir = origDataDir
		routerGOOS = origGOOS
		routerExecutable = origExecutable
		routerCgroupBudgetDir = origBudgetDir
		routerMountedPathsFn = origMounted
		routerEnterBudgetFn = origEnter
		routerSetMaxProcs = origMaxProcs
		setActiveSite(origSite)
	})
}

func TestRouterBudgetSameCleanPath(t *testing.T) {
	cases := []struct {
		name string
		a, b string
		want bool
	}{
		{name: "identical", a: "/srv/app/agent", b: "/srv/app/agent", want: true},
		{name: "trailing slash and spaces", a: " /srv/app/agent/ ", b: "/srv/app/./agent", want: true},
		{name: "different paths", a: "/srv/app/agent", b: "/srv/app/other", want: false},
		{name: "empty left", a: "", b: "/srv/app/agent", want: false},
		{name: "empty right", a: "/srv/app/agent", b: "   ", want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := sameCleanPath(tc.a, tc.b); got != tc.want {
				t.Fatalf("sameCleanPath(%q, %q) = %v, want %v", tc.a, tc.b, got, tc.want)
			}
		})
	}
}

func TestRouterBudgetStorageMount(t *testing.T) {
	saveRouterBudgetGlobals(t)

	cases := []struct {
		name    string
		site    *config.SiteConfig
		dataDir string
		want    string
	}{
		{
			name:    "nil site returns empty",
			site:    nil,
			dataDir: "/mnt/lab-app/agent",
			want:    "",
		},
		{
			name:    "neutral default does not guess /mnt prefix",
			site:    config.Default(),
			dataDir: "/mnt/lab-app/apps/hl-home",
			want:    "",
		},
		{
			name: "explicit primaryStorageMount wins",
			site: &config.SiteConfig{
				StorageMounts: config.StorageMountsConfig{PrimaryMount: "/srv/primary/"},
				DriveRoots:    []config.DriveRoot{{Key: "app", Path: "/srv/other"}},
			},
			dataDir: "/srv/other/agent",
			want:    "/srv/primary",
		},
		{
			name: "matches deepest DriveRoot when primaryMount unset",
			site: &config.SiteConfig{
				DriveRoots: []config.DriveRoot{
					{Key: "root", Path: "/"},
					{Key: "parent", Path: "/srv"},
					{Key: "app", Path: "/srv/storage-app", RequireMount: true},
					{Key: "blank", Path: "   "},
				},
			},
			dataDir: "/srv/storage-app/apps/hl-home",
			want:    "/srv/storage-app",
		},
		{
			name: "unmatched dataDir outside DriveRoots returns empty",
			site: &config.SiteConfig{
				DriveRoots: []config.DriveRoot{
					{Key: "data", Path: "/srv/data-disk", RequireMount: true},
				},
			},
			dataDir: "/var/lib/homelab-agent",
			want:    "",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.site != nil {
				tc.site.Normalize()
			}
			got := routerStorageMountForSite(tc.site, tc.dataDir)
			if got != tc.want {
				t.Fatalf("routerStorageMountForSite(%q) = %q, want %q", tc.dataDir, got, tc.want)
			}
			if tc.site != nil {
				setActiveSite(tc.site)
				if gotActive := routerStorageMount(tc.dataDir); gotActive != tc.want {
					t.Fatalf("routerStorageMount(%q) = %q, want %q", tc.dataDir, gotActive, tc.want)
				}
			}
		})
	}
}

// routerInitScript writes a homelab-agent init script that starts the service on dataDir.
func TestRouterBudgetVolumeReady(t *testing.T) {
	saveRouterBudgetGlobals(t)
	tmp := t.TempDir()
	existingDir := filepath.Join(tmp, "existing-data")
	if err := os.MkdirAll(existingDir, 0o700); err != nil {
		t.Fatal(err)
	}
	missingDir := filepath.Join(tmp, "missing-data")

	cases := []struct {
		name         string
		routerDir    string
		dataDir      string
		primaryMount string
		mounted      map[string]bool
		want         bool
	}{
		{
			name:         "non-router dataDir is always ready",
			routerDir:    "/srv/app/agent",
			dataDir:      "/tmp/dev-agent",
			primaryMount: "/srv/app",
			mounted:      map[string]bool{},
			want:         true,
		},
		{
			name:         "configured mount present",
			routerDir:    "/srv/app/agent",
			dataDir:      "/srv/app/agent",
			primaryMount: "/srv/app",
			mounted:      map[string]bool{"/srv/app": true},
			want:         true,
		},
		{
			name:         "configured mount missing",
			routerDir:    "/srv/app/agent",
			dataDir:      "/srv/app/agent",
			primaryMount: "/srv/app",
			mounted:      map[string]bool{"/srv/other": true},
			want:         false,
		},
		{
			name:         "no primaryMount falls back to existing dataDir stat",
			routerDir:    existingDir,
			dataDir:      existingDir,
			primaryMount: "",
			mounted:      map[string]bool{},
			want:         true,
		},
		{
			name:         "no primaryMount fails when dataDir missing",
			routerDir:    missingDir,
			dataDir:      missingDir,
			primaryMount: "",
			mounted:      map[string]bool{},
			want:         false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			routerDataDir = tc.routerDir
			site := config.Default()
			site.StorageMounts.PrimaryMount = tc.primaryMount
			site.Normalize()
			setActiveSite(site)
			routerMountedPathsFn = func() map[string]bool { return tc.mounted }
			if got := routerVolumeReady(tc.dataDir); got != tc.want {
				t.Fatalf("routerVolumeReady(%q) = %v, want %v", tc.dataDir, got, tc.want)
			}
		})
	}
}

type prepareRouterScenario struct {
	name            string
	goos            string
	envRouterMode   string
	serviceBinary   bool
	dataDir         string
	mounted         map[string]bool
	enterErr        error
	wantErrSubstr   string
	wantInstalled   bool
	wantEnterCalled bool
	wantMaxProcs    int
}

func runPrepareRouterScenario(t *testing.T, tc prepareRouterScenario) {
	t.Helper()
	saveRouterBudgetGlobals(t)
	installedRouter = false
	routerDataDir = "/var/lib/homelab-agent"
	setActiveSite(config.Default())
	routerGOOS = tc.goos
	if tc.serviceBinary {
		routerExecutable = func() (string, error) { return "/usr/local/bin/homelab-agent", nil }
	}
	routerMountedPathsFn = func() map[string]bool { return tc.mounted }
	t.Setenv("HOMELAB_ROUTER_MODE", tc.envRouterMode)
	t.Setenv("GOMAXPROCS", "")

	enterCalled := false
	routerEnterBudgetFn = func(dir string, pid int) error {
		enterCalled = true
		if dir != routerCgroupBudgetDir || pid <= 0 {
			t.Errorf("unexpected enterBudget args: dir=%q pid=%d", dir, pid)
		}
		return tc.enterErr
	}
	maxProcsGot := 0
	routerSetMaxProcs = func(n int) int {
		maxProcsGot = n
		return n
	}

	err := prepareRouter(Config{DataDir: tc.dataDir})
	if tc.wantErrSubstr != "" {
		if err == nil || !strings.Contains(err.Error(), tc.wantErrSubstr) {
			t.Fatalf("prepareRouter() err = %v, want substring %q", err, tc.wantErrSubstr)
		}
	} else if err != nil {
		t.Fatalf("prepareRouter() unexpected error: %v", err)
	}
	if installedRouter != tc.wantInstalled {
		t.Fatalf("installedRouter = %v, want %v", installedRouter, tc.wantInstalled)
	}
	if !tc.wantInstalled {
		startRouterWorker(func(func()) { t.Fatal("rescue, policy6 or guardian worker enabled") }, func() {})
		w := httptest.NewRecorder()
		gatewayStorageRoutes{deps: confirmedRouterRequest{}}.handleSambaSharesPost(w, httptest.NewRequest("POST", "/", strings.NewReader(`{"action":"create","name":"fixture"}`)))
		if w.Code != http.StatusServiceUnavailable {
			t.Fatalf("Samba status %d", w.Code)
		}
	}
	if enterCalled != tc.wantEnterCalled {
		t.Fatalf("enterBudget called = %v, want %v", enterCalled, tc.wantEnterCalled)
	}
	if maxProcsGot != tc.wantMaxProcs {
		t.Fatalf("GOMAXPROCS set = %d, want %d", maxProcsGot, tc.wantMaxProcs)
	}
}

func TestRouterBudgetPrepareRouter(t *testing.T) {
	tmp := t.TempDir()

	siteDir := filepath.Join(tmp, "site-present")
	if err := os.MkdirAll(siteDir, 0o700); err != nil {
		t.Fatal(err)
	}
	siteJSON := `{"storageMounts":{"primaryMount":"/srv/lab-primary","routerDataDir":"` + siteDir + `"}}`
	if err := os.WriteFile(filepath.Join(siteDir, "site.json"), []byte(siteJSON), 0o600); err != nil {
		t.Fatal(err)
	}

	noSiteDir := filepath.Join(tmp, "no-site")
	if err := os.MkdirAll(noSiteDir, 0o700); err != nil {
		t.Fatal(err)
	}

	// optDir is an <root>/opt/homelab-os/data whose site.json names it as routerDataDir.
	optDir := func(routerMode string) string {
		dir := filepath.Join(t.TempDir(), "opt", "homelab-os", "data")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		body := `{` + routerMode + `"storageMounts":{"routerDataDir":"` + dir + `"}}`
		if err := os.WriteFile(filepath.Join(dir, "site.json"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return dir
	}

	cases := []prepareRouterScenario{
		{
			name:            "a) site.json present with routerDataDir and mounted storage",
			goos:            "linux",
			serviceBinary:   true,
			dataDir:         siteDir,
			mounted:         map[string]bool{"/srv/lab-primary": true},
			wantInstalled:   true,
			wantEnterCalled: true,
			wantMaxProcs:    2,
		},
		{
			name:          "a2) site.json present but primaryMount unmounted refuses start",
			goos:          "linux",
			serviceBinary: true,
			dataDir:       siteDir,
			mounted:       map[string]bool{},
			wantErrSubstr: "not mounted",
		},
		{
			name: "matching directory with trailing slash", goos: "linux", serviceBinary: true,
			dataDir: siteDir + "/", mounted: map[string]bool{"/srv/lab-primary": true},
			wantInstalled: true, wantEnterCalled: true, wantMaxProcs: 2,
		},
		{name: "environment cannot bind arbitrary data", goos: "linux", serviceBinary: true, envRouterMode: "1", dataDir: noSiteDir},
		{name: "matching data alone", goos: "linux", dataDir: optDir("")},
		{name: "routerMode cannot enable installed features", goos: "linux", dataDir: optDir(`"routerMode":true,`)},
		{name: "environment cannot enable installed features", goos: "linux", envRouterMode: "1", dataDir: optDir("")},
		{name: "non-linux", goos: "darwin", serviceBinary: true, dataDir: siteDir},
		{
			name:            "enterBudget failure propagates without setting installedRouter",
			goos:            "linux",
			serviceBinary:   true,
			dataDir:         siteDir,
			mounted:         map[string]bool{"/srv/lab-primary": true},
			enterErr:        errors.New("cgroup write failed"),
			wantErrSubstr:   "cgroup write failed",
			wantEnterCalled: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			runPrepareRouterScenario(t, tc)
		})
	}
}

func TestRouterBudgetPrepareRouterWarnsOnMismatch(t *testing.T) {
	var logs bytes.Buffer
	defer log.SetOutput(log.Writer())
	log.SetOutput(&logs)
	dir := t.TempDir()
	runPrepareRouterScenario(t, prepareRouterScenario{goos: "linux", serviceBinary: true, dataDir: dir})
	for _, want := range []string{"WARN", dir, "/var/lib/homelab-agent"} {
		if !strings.Contains(logs.String(), want) {
			t.Fatalf("missing %q in log %q", want, logs.String())
		}
	}
}

// An /opt install outside router mode still loads the read-only data named in site.json.
func TestOptInstallStartsCountryDB(t *testing.T) {
	saveRouterBudgetGlobals(t)
	installedRouter = false
	a := rhcNewAgent(t, "")
	if a.life.cfg.DataDir == routerDataDir {
		t.Fatal("fixture must not use the router data directory")
	}
	started := make(chan struct{})
	a.sub.traffic.watchCountryDB = func(context.Context) { close(started) }
	a.life.cancel() // the other workers stop at once
	a.startBackgroundWorkers()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("country database loader not started")
	}
	a.life.workers.Wait()
}

func TestRouterBudgetEnterBudget(t *testing.T) {
	t.Run("writes all cgroup limit files", func(t *testing.T) {
		cgDir := filepath.Join(t.TempDir(), "cgroup-homelab")
		if err := os.MkdirAll(cgDir, 0o755); err != nil {
			t.Fatal(err)
		}
		keys := []string{"memory.max", "memory.high", "cpu.max", "cpu.weight", "memory.oom.group", "pids.max", "cgroup.procs"}
		for _, k := range keys {
			if err := os.WriteFile(filepath.Join(cgDir, k), nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if err := enterBudget(cgDir, 4242); err != nil {
			t.Fatalf("enterBudget() error: %v", err)
		}
		gotProcs, err := os.ReadFile(filepath.Join(cgDir, "cgroup.procs"))
		if err != nil || strings.TrimSpace(string(gotProcs)) != "4242" {
			t.Fatalf("cgroup.procs = %q (%v), want 4242", string(gotProcs), err)
		}
		gotMem, err := os.ReadFile(filepath.Join(cgDir, "memory.max"))
		if err != nil || strings.TrimSpace(string(gotMem)) != "536870912" {
			t.Fatalf("memory.max = %q (%v), want 536870912", string(gotMem), err)
		}
	})

	t.Run("fails when cgroup files absent", func(t *testing.T) {
		cgDir := filepath.Join(t.TempDir(), "new-cgroup")
		if err := enterBudget(cgDir, 1234); err == nil {
			t.Fatal("expected error when cgroup control files do not exist")
		}
	})

	t.Run("fails when parent path is a regular file", func(t *testing.T) {
		blocker := filepath.Join(t.TempDir(), "blocker")
		if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := enterBudget(filepath.Join(blocker, "cg"), 1234); err == nil {
			t.Fatal("expected error when Mkdir fails")
		}
	})
}

type confirmedRouterRequest struct{ gatewayRoutesDeps }

func (confirmedRouterRequest) Confirmed(*http.Request, string, string) bool { return true }
