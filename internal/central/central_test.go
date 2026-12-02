package central_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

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
