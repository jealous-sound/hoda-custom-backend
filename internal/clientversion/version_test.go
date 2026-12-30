package clientversion

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func mustParse(t *testing.T, text string) Version {
	t.Helper()
	version, ok := Parse(text)
	if !ok {
		t.Fatalf("Parse(%q) failed", text)
	}
	return version
}

func TestParseAcceptsTagsAndDescribeOutput(t *testing.T) {
	for _, text := range []string{
		"v0.4.0", "0.4.0", "v1.12.3", "v0.5.0-rc.1", "v0.4.0-3-gabc1234", "v0.5.0-rc.1-2-g0f3a9c1",
		"v0.4.0-dirty", "v0.4.0-3-gabc1234-dirty",
	} {
		if _, ok := Parse(text); !ok {
			t.Errorf("Parse(%q) failed", text)
		}
	}
}

func TestParseRejectsBuildsWithoutAVersionTag(t *testing.T) {
	for _, text := range []string{
		"", "dev", "abc1234", "abc1234-dirty", "v0.4", "v0.4.0.1", "version", "v0.43.0-" + strings.Repeat("x", 64),
	} {
		if _, ok := Parse(text); ok {
			t.Errorf("Parse(%q) succeeded", text)
		}
	}
}

func TestCompareOrdersReleasesCandidatesAndLaterCommits(t *testing.T) {
	ordered := []string{
		"v0.3.9",
		"v0.4.0-rc.1",
		"v0.4.0-rc.1-4-gabc1234",
		"v0.4.0-rc.2",
		"v0.4.0-rc.10",
		"v0.4.0",
		"v0.4.0-1-gabc1234",
		"v0.4.0-12-gabc1234",
		"v0.4.1",
		"v0.10.0",
		"v1.0.0",
	}
	for i := 0; i+1 < len(ordered); i++ {
		lower, higher := mustParse(t, ordered[i]), mustParse(t, ordered[i+1])
		if !lower.Older(higher) || higher.Older(lower) {
			t.Errorf("%s should be older than %s", ordered[i], ordered[i+1])
		}
	}
}

func TestDirtyBuildCountsAsItsCommit(t *testing.T) {
	if order := mustParse(t, "v0.4.0-dirty").Compare(mustParse(t, "v0.4.0")); order != 0 {
		t.Fatalf("dirty v0.4.0 compares %d to v0.4.0", order)
	}
}

func TestFromUserAgentReadsTheClientProduct(t *testing.T) {
	version, ok := FromUserAgent("HeroesOfDragonAge/v0.4.0-2-gabc1234")
	if !ok || version.String() != "v0.4.0-2-gabc1234" {
		t.Fatalf("got %q, %v", version, ok)
	}
	if _, ok := FromUserAgent("HeroesOfDragonAge/dev"); ok {
		t.Fatal("dev build parsed as a version")
	}
	if _, ok := FromUserAgent("curl/8.7.1"); ok {
		t.Fatal("curl parsed as the client")
	}
}

func TestFromClientHeaderReadsTheBuildAndPlatform(t *testing.T) {
	version, platform, found := FromClientHeader("HeroesOfDragonAge/v0.34.0 web")
	if !found || version.String() != "v0.34.0" || platform != PlatformWeb {
		t.Fatalf("got %q, %q, %v", version, platform, found)
	}
	version, platform, found = FromClientHeader("HeroesOfDragonAge/dev macos")
	if !found || version.Known() || platform != PlatformMacOS {
		t.Fatalf("dev build got %q, %q, %v; want its platform without a version", version, platform, found)
	}
	if _, platform, found = FromClientHeader("HeroesOfDragonAge/v0.55.0 android"); !found || platform != PlatformAndroid {
		t.Fatalf("the Android build read as %q, %v", platform, found)
	}
	if _, platform, found = FromClientHeader("HeroesOfDragonAge/v0.34.0 toaster"); !found || platform != PlatformOther {
		t.Fatalf("unlisted platform read as %q, %v", platform, found)
	}
	if _, _, found = FromClientHeader("web"); found {
		t.Fatal("a header without the client product was read as the client")
	}
}

func TestNewestPrefersTheKnownHigherVersion(t *testing.T) {
	low, high := mustParse(t, "v0.4.0"), mustParse(t, "v0.5.0")
	if got := Newest(low, high).String(); got != "v0.5.0" {
		t.Fatalf("Newest = %s", got)
	}
	if got := Newest(Version{}, low).String(); got != "v0.4.0" {
		t.Fatalf("Newest with unknown = %s", got)
	}
	if got := Newest(high, Version{}).String(); got != "v0.5.0" {
		t.Fatalf("Newest with unknown second = %s", got)
	}
}

func TestReleaseFeedKeepsTheLastVersionAcrossUnchangedAndFailedFetches(t *testing.T) {
	status := http.StatusOK
	var conditional string
	feed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conditional = r.Header.Get("If-None-Match")
		if r.Header.Get("User-Agent") == "" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if status != http.StatusOK {
			w.WriteHeader(status)
			return
		}
		w.Header().Set("ETag", `"r1"`)
		w.Write([]byte(`{"format":1,"version":"v0.5.0","builds":[]}`))
	}))
	defer feed.Close()
	releases := NewReleaseFeed(feed.URL, feed.Client())

	if releases.Latest().Known() {
		t.Fatal("latest known before the first fetch")
	}
	if err := releases.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := releases.Latest().String(); got != "v0.5.0" {
		t.Fatalf("latest = %q", got)
	}

	status = http.StatusNotModified
	if err := releases.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	if conditional != `"r1"` {
		t.Fatalf("If-None-Match = %q", conditional)
	}

	status = http.StatusInternalServerError
	if err := releases.Refresh(context.Background()); err == nil {
		t.Fatal("failed fetch reported no error")
	}
	if got := releases.Latest().String(); got != "v0.5.0" {
		t.Fatalf("latest after failures = %q", got)
	}
}

func TestReleaseFeedFollowsTheLatestDownloadRedirect(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/releases/latest/download/client-update.json", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/releases/download/v0.6.0/client-update.json", http.StatusFound)
	})
	mux.HandleFunc("/releases/download/v0.6.0/client-update.json", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"format":1,"version":"v0.6.0","builds":[]}`))
	})
	feed := httptest.NewServer(mux)
	defer feed.Close()
	releases := NewReleaseFeed(feed.URL+"/releases/latest/download/client-update.json", feed.Client())

	if err := releases.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := releases.Latest().String(); got != "v0.6.0" {
		t.Fatalf("latest = %q", got)
	}
}

func TestReleaseFeedRefusesAnUpdateFileWithoutAVersion(t *testing.T) {
	body := `{"format":1,"version":"v0.5.0","builds":[]}`
	feed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(body))
	}))
	defer feed.Close()
	releases := NewReleaseFeed(feed.URL, feed.Client())
	if err := releases.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}

	body = `{"format":1,"builds":[]}`
	if err := releases.Refresh(context.Background()); err == nil {
		t.Fatal("update file without a version reported no error")
	}
	if got := releases.Latest().String(); got != "v0.5.0" {
		t.Fatalf("latest after a versionless file = %q", got)
	}
}
