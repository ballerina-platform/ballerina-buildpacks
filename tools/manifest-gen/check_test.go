package main

import (
	"strings"
	"testing"

	"github.com/ballerina-platform/ballerina-buildpacks/internal/central"
)

func dist(v, java string) distribution {
	return distribution{Distribution: central.Distribution{Version: v}, java: java}
}

func TestCheckJREs(t *testing.T) {
	var jres []jre
	for _, kind := range []imageType{jreImage, jdkImage} {
		jres = append(jres,
			jre{kind: kind, version: "21.0.13+9", arch: "amd64"}, jre{kind: kind, version: "21.0.13+9", arch: "arm64"},
			jre{kind: kind, version: "25.0.5+8", arch: "amd64"}, jre{kind: kind, version: "25.0.3+9", arch: "arm64"},
		)
	}

	if err := checkJREs([]distribution{dist("2201.13.7", "21.0.5+11"), dist("2201.14.1", "25.0.3+9")}, jres); err != nil {
		t.Errorf("unexpected error: %v", err)
	}

	err := checkJREs([]distribution{dist("2201.14.2", "25.0.5+8"), dist("2201.8.5", "17.0.7+7")}, jres)
	if err == nil {
		t.Fatal("expected an error")
	}
	for _, want := range []string{
		"Ballerina 2201.14.2 declares JRE 25.0.5+8, and the newest Temurin JRE on arm64 is older: 25.0.3+9",
		"Ballerina 2201.8.5 needs Java 17, and there is no JRE for it on amd64",
		"Ballerina 2201.14.2 declares JRE 25.0.5+8, and the newest Temurin JDK on arm64 is older: 25.0.3+9",
		"Ballerina 2201.8.5 needs Java 17, and there is no JDK for it on amd64",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error lacks %q:\n%v", want, err)
		}
	}
	if strings.Contains(err.Error(), "on amd64 is older") {
		t.Errorf("amd64 25.0.5+8 is not older than 25.0.5+8:\n%v", err)
	}
}

func TestCheckJREsWantsAJDKToo(t *testing.T) {
	jres := []jre{{kind: jreImage, version: "21.0.13+9", arch: "amd64"}, {kind: jreImage, version: "21.0.13+9", arch: "arm64"}}
	err := checkJREs([]distribution{dist("2201.13.7", "21.0.5+11")}, jres)
	if err == nil || !strings.Contains(err.Error(), "there is no JDK for it on amd64") {
		t.Errorf("expected a missing JDK, got %v", err)
	}
}

// Central can declare a four-part JRE, which the manifest holds in Adoptium's semver form.
func TestCheckJREsFourPartVersion(t *testing.T) {
	var jres []jre
	for _, kind := range []imageType{jreImage, jdkImage} {
		for _, arch := range []string{"amd64", "arm64"} {
			jres = append(jres, jre{kind: kind, version: "11.0.33+100000001", arch: arch})
		}
	}
	if err := checkJREs([]distribution{dist("2201.3.5", "11.0.33.1+1")}, jres); err != nil {
		t.Errorf("unexpected error: %v", err)
	}
}
