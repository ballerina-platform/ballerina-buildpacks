package central_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Masterminds/semver/v3"

	"github.com/ballerina-platform/ballerina-buildpacks/internal/central"
)

func TestJavaVersion(t *testing.T) {
	for in, want := range map[string]string{
		"jdk-21.0.5+11-jre":  "21.0.5+11",
		"jdk-11.0.15 10-jre": "11.0.15+10",
		"jdk-25.0.3+9-jre":   "25.0.3+9",
	} {
		d := central.Distribution{Version: "x", Dependencies: []central.Dependency{{Name: in}}}
		got, err := d.JavaVersion()
		if err != nil || got != want {
			t.Errorf("JavaVersion(%q) = %q, %v", in, got, err)
		}
	}
	if _, err := (central.Distribution{Version: "x"}).JavaVersion(); err == nil {
		t.Error("expected an error with no dependencies")
	}
}

func TestDistributionsSendsUpdaterUserAgent(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.UserAgent() != central.UserAgent {
			http.Error(w, `{"msg":"unsupported format provided for user agent"}`, http.StatusBadRequest)
			return
		}
		_, _ = w.Write([]byte(`{"list":[{"version":"2201.13.7","location":"https://example/b.zip","hash":"abc","dependencies":[{"name":"jdk-21.0.5+11-jre"}]}]}`))
	}))
	defer srv.Close()

	c := central.New()
	c.URL = srv.URL
	got, err := c.Distributions(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Version != "2201.13.7" || got[0].Hash != "abc" {
		t.Errorf("got %+v", got)
	}
}

func TestFind(t *testing.T) {
	list := []central.Distribution{{Version: "2201.13.7"}, {Version: "2201.14.2"}, {Version: "slbeta6"}}
	if d, ok := central.Find(list, "2201.14.2"); !ok || d.Version != "2201.14.2" {
		t.Errorf("Find = %+v, %v", d, ok)
	}
	if _, ok := central.Find(list, "2201.14"); ok {
		t.Error("Find matched a partial version")
	}
}

func TestSHA256(t *testing.T) {
	h := "EA861AD6BB46123BA97DFF9DAE0F219273F214AD8E096FC9257015002FDEE19F"
	got, err := central.Distribution{Hash: h}.SHA256()
	if err != nil || got != strings.ToLower(h) {
		t.Errorf("SHA256 = %q, %v", got, err)
	}
	for _, bad := range []string{"", "abc", strings.Repeat("z", 64)} {
		if _, err := (central.Distribution{Version: "x", Hash: bad}).SHA256(); err == nil {
			t.Errorf("%q: expected an error", bad)
		}
	}
}

func TestReleases(t *testing.T) {
	list := []central.Distribution{
		{Version: "2201.13.7"}, {Version: "1.2.38"}, {Version: "slbeta6"}, {Version: "2201.0.0-rc1"},
		{Version: "2201.14.2"}, {Version: "2201.8.5"}, {Version: "2201.14.0"},
	}
	var got []string
	for _, d := range central.Releases(list, nil) {
		got = append(got, d.Version)
	}
	if strings.Join(got, ",") != "2201.14.2,2201.14.0,2201.13.7,2201.8.5" {
		t.Errorf("got %q", got)
	}

	got = nil
	for _, d := range central.Releases(list, semver.MustParse("2201.13.0")) {
		got = append(got, d.Version)
	}
	if strings.Join(got, ",") != "2201.14.2,2201.14.0,2201.13.7" {
		t.Errorf("with floor, got %q", got)
	}
}
