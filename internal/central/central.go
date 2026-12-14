// Package central is a client for Ballerina Central's update-tool API, which lists every
// distribution with its download location, SHA-256 and required JRE.
package central

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/Masterminds/semver/v3"
)

const (
	// DistributionsURL lists all distributions.
	DistributionsURL = "https://api.central.ballerina.io/2.0/update-tool/distributions"

	// UserAgent must look like the Ballerina updater's; Central rejects other formats with
	// "unsupported format provided for user agent". The values themselves are not significant.
	UserAgent = "ballerina/2201.14.0 (linux-64) Updater/1.6.0"
)

// Distribution is one entry of the update-tool distribution list.
type Distribution struct {
	Version      string       `json:"version"`
	Location     string       `json:"location"`
	Hash         string       `json:"hash"`
	Dependencies []Dependency `json:"dependencies"`
}

// Dependency is a runtime dependency of a distribution, in practice its JRE.
type Dependency struct {
	Name string `json:"name"`
}

// JavaVersion returns the JRE version Central declares, e.g. "21.0.5+11" for "jdk-21.0.5+11-jre".
// Some old entries carry a space where the "+" was, so that is repaired too.
func (d Distribution) JavaVersion() (string, error) {
	for _, dep := range d.Dependencies {
		name := strings.ReplaceAll(dep.Name, " ", "+")
		if v, ok := strings.CutPrefix(name, "jdk-"); ok {
			return strings.TrimSuffix(v, "-jre"), nil
		}
	}
	return "", fmt.Errorf("distribution %s declares no jdk-*-jre dependency", d.Version)
}

// Releases returns the Swan Lake (2201.x) releases in a list Distributions returned, newest first.
// Central's list isn't in version order and also has 1.x releases and milestones such as
// slbeta6 or 2201.0.0-rc1, which are left out. With a floor, older releases are left out too.
func Releases(list []Distribution, floor *semver.Version) []Distribution {
	type release struct {
		d Distribution
		v *semver.Version
	}
	var out []release
	for _, d := range list {
		v, err := semver.NewVersion(strings.TrimSpace(d.Version))
		if err != nil || v.Prerelease() != "" || v.Major() != 2201 || (floor != nil && v.LessThan(floor)) {
			continue
		}
		out = append(out, release{d, v})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].v.GreaterThan(out[j].v) })
	ds := make([]Distribution, len(out))
	for i, r := range out {
		ds[i] = r.d
	}
	return ds
}

// Find returns the distribution with exactly this version from a list Distributions returned.
func Find(list []Distribution, version string) (Distribution, bool) {
	version = strings.TrimSpace(version)
	for _, d := range list {
		if strings.TrimSpace(d.Version) == version {
			return d, true
		}
	}
	return Distribution{}, false
}

// SHA256 returns the distribution's hash after checking that it is a hex-encoded SHA-256.
func (d Distribution) SHA256() (string, error) {
	h := strings.ToLower(strings.TrimSpace(d.Hash))
	if len(h) != 64 {
		return "", fmt.Errorf("Ballerina Central lists no SHA-256 for distribution %s", d.Version)
	}
	if _, err := hex.DecodeString(h); err != nil {
		return "", fmt.Errorf("Ballerina Central lists an invalid SHA-256 for distribution %s: %q", d.Version, d.Hash)
	}
	return h, nil
}

// Client calls the update-tool API.
type Client struct {
	HTTP *http.Client
	URL  string
}

// New returns a client for the public Central API.
func New() Client {
	return Client{HTTP: &http.Client{Timeout: 60 * time.Second}, URL: DistributionsURL}
}

// Distributions returns every distribution Central lists, in Central's order (which is not
// version order).
func (c Client) Distributions(ctx context.Context) ([]Distribution, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.URL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", UserAgent)
	req.Header.Set("Accept", "application/json")

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("unable to reach Ballerina Central\n%w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("unable to read Ballerina Central response\n%w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("Ballerina Central returned %s: %s", resp.Status, strings.TrimSpace(string(body)))
	}

	var out struct {
		List []Distribution `json:"list"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("unable to decode Ballerina Central response\n%w", err)
	}
	return out.List, nil
}
