package distribution_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/buildpacks/libcnb/v2"
	"github.com/paketo-buildpacks/libpak/v2/log"

	"github.com/ballerina-platform/ballerina-buildpacks/buildpacks/distribution/distribution"
	"github.com/ballerina-platform/ballerina-buildpacks/internal/central"
)

const hash = "ea861ad6bb46123ba97dff9dae0f219273f214ad8e096fc9257015002fdee19f"

// fakeCentral serves the update-tool API from httptest and counts the calls, so tests can tell
// whether Central was asked.
type fakeCentral struct {
	list  []central.Distribution
	fail  bool
	calls int
}

func (f *fakeCentral) client(t *testing.T) central.Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.calls++
		if f.fail {
			http.Error(w, "unavailable", http.StatusServiceUnavailable)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]interface{}{"list": f.list})
	}))
	t.Cleanup(srv.Close)
	c := central.New()
	c.URL = srv.URL
	return c
}

var centralList = []central.Distribution{
	{Version: "2201.14.2", Location: "https://dist.ballerina.io/downloads/2201.14.2/ballerina-2201.14.2.zip", Hash: hash,
		Dependencies: []central.Dependency{{Name: "jdk-25.0.5+8-jre"}}},
	{Version: "2201.99.0", Location: "https://dist.ballerina.io/downloads/2201.99.0/ballerina-2201.99.0.zip", Hash: hash,
		Dependencies: []central.Dependency{{Name: "jdk-29.0.1+1-jre"}}},
	{Version: "2201.98.0", Location: "https://dist.ballerina.io/downloads/2201.98.0/ballerina-2201.98.0.zip", Hash: "abc",
		Dependencies: []central.Dependency{{Name: "jdk-25.0.5+8-jre"}}},
}

func detectContext(t *testing.T, ballerinaToml string) libcnb.DetectContext {
	t.Helper()
	app := t.TempDir()
	if err := os.WriteFile(filepath.Join(app, "Ballerina.toml"), []byte(ballerinaToml), 0o644); err != nil {
		t.Fatal(err)
	}
	return libcnb.DetectContext{
		ApplicationPath: app,
		Buildpack: libcnb.Buildpack{Metadata: map[string]interface{}{
			"configurations": []map[string]interface{}{
				{"name": "BP_BALLERINA_VERSION", "default": ""},
				{"name": "BP_BALLERINA_PROJECT_PATH", "default": ""},
				{"name": "BP_BALLERINA_OFFLINE", "default": "false"},
			},
			"ballerina-distributions": []map[string]interface{}{
				{"version": "2201.14.1", "java-version": "25.0.3+9"},
				{"version": "2201.13.7", "java-version": "21.0.5+11"},
			},
		}},
	}
}

func detect(t *testing.T, c *fakeCentral, ctx libcnb.DetectContext) (libcnb.DetectResult, error) {
	t.Helper()
	d := distribution.Detector{Logger: log.NewPaketoLogger(&bytes.Buffer{}), Central: c.client(t)}
	return d.Detect(ctx)
}

func requirement(t *testing.T, r libcnb.DetectResult, name string) map[string]interface{} {
	t.Helper()
	for _, req := range r.Plans[0].Requires {
		if req.Name == name {
			return req.Metadata
		}
	}
	t.Fatalf("no %s requirement in %+v", name, r.Plans)
	return nil
}

func TestDetectManifestVersionDoesNotCallCentral(t *testing.T) {
	c := &fakeCentral{list: centralList}
	r, err := detect(t, c, detectContext(t, "[package]\ndistribution = \"2201.13.7\"\n"))
	if err != nil {
		t.Fatal(err)
	}
	if c.calls != 0 {
		t.Errorf("Central was called %d times", c.calls)
	}
	b := requirement(t, r, "ballerina")
	if b["version"] != "2201.13.7" || b["location"] != nil || b["sha256"] != nil {
		t.Errorf("ballerina metadata %+v", b)
	}
}

func TestDetectFallsBackToCentral(t *testing.T) {
	for name, setup := range map[string]func(t *testing.T) libcnb.DetectContext{
		"Ballerina.toml": func(t *testing.T) libcnb.DetectContext {
			return detectContext(t, "[package]\ndistribution = \"2201.14.2\"\n")
		},
		"BP_BALLERINA_VERSION": func(t *testing.T) libcnb.DetectContext {
			t.Setenv("BP_BALLERINA_VERSION", "2201.14.2")
			return detectContext(t, "[package]\n")
		},
	} {
		t.Run(name, func(t *testing.T) {
			c := &fakeCentral{list: centralList}
			r, err := detect(t, c, setup(t))
			if err != nil {
				t.Fatal(err)
			}
			b := requirement(t, r, "ballerina")
			if b["version"] != "2201.14.2" || b["pinned"] != true ||
				b["location"] != centralList[0].Location || b["sha256"] != hash {
				t.Errorf("ballerina metadata %+v", b)
			}
			if j := requirement(t, r, "jre"); j["version"] != "25" {
				t.Errorf("jre metadata %+v", j)
			}
		})
	}
}

func TestDetectConstraintDoesNotCallCentral(t *testing.T) {
	t.Setenv("BP_BALLERINA_VERSION", "2201.14.*")
	c := &fakeCentral{list: centralList}
	r, err := detect(t, c, detectContext(t, "[package]\n"))
	if err != nil {
		t.Fatal(err)
	}
	if c.calls != 0 || requirement(t, r, "ballerina")["version"] != "2201.14.1" {
		t.Errorf("calls=%d, plan %+v", c.calls, r.Plans)
	}

	t.Setenv("BP_BALLERINA_VERSION", "2201.15.*")
	if _, err := detect(t, c, detectContext(t, "[package]\n")); err == nil || c.calls != 0 {
		t.Errorf("expected a manifest-only failure, got %v with %d calls", err, c.calls)
	}
}

func TestDetectFailures(t *testing.T) {
	for _, tc := range []struct {
		name    string
		pin     string
		offline bool
		central *fakeCentral
		want    []string
	}{
		{"not in Central either", "2201.13.3", false, &fakeCentral{list: centralList},
			[]string{"2201.13.3", "2201.13.7 to 2201.14.1"}},
		{"offline", "2201.14.2", true, &fakeCentral{list: centralList},
			[]string{"2201.14.2", "BP_BALLERINA_OFFLINE"}},
		{"Central unreachable", "2201.14.2", false, &fakeCentral{fail: true},
			[]string{"2201.14.2", "503"}},
		{"Java release not in the JRE manifest", "2201.99.0", false, &fakeCentral{list: centralList},
			[]string{"Java 29", "only Java 21, 25"}},
		{"bad hash", "2201.98.0", false, &fakeCentral{list: centralList},
			[]string{"SHA-256", "2201.98.0"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.offline {
				t.Setenv("BP_BALLERINA_OFFLINE", "true")
			}
			_, err := detect(t, tc.central, detectContext(t, "[package]\ndistribution = \""+tc.pin+"\"\n"))
			if err == nil {
				t.Fatal("expected an error")
			}
			for _, w := range tc.want {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("error %q does not mention %q", err, w)
				}
			}
			if tc.offline && tc.central.calls != 0 {
				t.Errorf("Central was called offline")
			}
		})
	}
}

func TestDetectLatestOnline(t *testing.T) {
	newer := central.Distribution{Version: "2201.14.2", Location: "https://dist.ballerina.io/downloads/2201.14.2/ballerina-2201.14.2.zip",
		Hash: hash, Dependencies: []central.Dependency{{Name: "jdk-25.0.5+8-jre"}}}
	listed := central.Distribution{Version: "2201.14.1", Location: "https://dist.ballerina.io/downloads/2201.14.1/ballerina-2201.14.1.zip",
		Hash: hash, Dependencies: []central.Dependency{{Name: "jdk-25.0.3+9-jre"}}}
	milestone := central.Distribution{Version: "2201.15.0-m1", Hash: hash, Dependencies: []central.Dependency{{Name: "jdk-25.0.5+8-jre"}}}
	old := central.Distribution{Version: "1.2.38", Hash: hash, Dependencies: []central.Dependency{{Name: "jdk8u265-b01-jre"}}}

	for _, tc := range []struct {
		name         string
		list         []central.Distribution
		want         string
		wantLocation interface{}
	}{
		{"newer than the manifest", []central.Distribution{old, listed, milestone, newer}, "2201.14.2", newer.Location},
		{"the manifest's newest", []central.Distribution{old, milestone, listed}, "2201.14.1", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("BP_BALLERINA_VERSION", "latest-online")
			c := &fakeCentral{list: tc.list}
			r, err := detect(t, c, detectContext(t, "[package]\ndistribution = \"2201.13.7\"\n"))
			if err != nil {
				t.Fatal(err)
			}
			b := requirement(t, r, "ballerina")
			if b["version"] != tc.want || b["location"] != tc.wantLocation ||
				b["source"] != "BP_BALLERINA_VERSION=latest-online" || b["pinned"] != false {
				t.Errorf("ballerina metadata %+v", b)
			}
			if c.calls != 1 {
				t.Errorf("Central was called %d times", c.calls)
			}
		})
	}
}

func TestDetectLatestOnlineFailures(t *testing.T) {
	for _, tc := range []struct {
		name    string
		offline bool
		central *fakeCentral
		want    string
	}{
		{"offline", true, &fakeCentral{list: centralList}, "BP_BALLERINA_OFFLINE"},
		{"Central unreachable", false, &fakeCentral{fail: true}, "503"},
		{"no releases", false, &fakeCentral{list: []central.Distribution{{Version: "slbeta6"}}}, "no 2201.x release"},
		{"Java release not in the JRE manifest", false, &fakeCentral{list: centralList}, "Java 29"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("BP_BALLERINA_VERSION", "latest-online")
			if tc.offline {
				t.Setenv("BP_BALLERINA_OFFLINE", "true")
			}
			_, err := detect(t, tc.central, detectContext(t, "[package]\n"))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("expected an error mentioning %q, got %v", tc.want, err)
			}
			if tc.offline && tc.central.calls != 0 {
				t.Error("Central was called offline")
			}
		})
	}
}
