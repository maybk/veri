package update

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"veri/internal/core"
	"veri/internal/httpx"
)

func TestUpdaterFallbackToRedirectOnAPIRateLimit(t *testing.T) {
	t.Parallel()

	archiveBytes := makeArchiveBytes(t, "darwin", []byte("veri-v0.3.0-darwin"))
	assetName := "veri-0.3.0-darwin-arm64.tar.gz"
	digest := sha256Hex(archiveBytes)

	var tagPageHits atomic.Int32
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/latest":
			w.WriteHeader(http.StatusForbidden)
		case "/releases/latest":
			http.Redirect(w, r, srv.URL+"/releases/tag/v0.3.0", http.StatusFound)
		case "/releases/tag/v0.3.0":
			tagPageHits.Add(1)
			w.WriteHeader(http.StatusOK)
		case "/download/v0.3.0/SHA256SUMS.txt":
			_, _ = fmt.Fprintf(w, "%s  %s\n", digest, assetName)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	apiClient, err := httpx.NewAPIClient(httpx.Options{})
	if err != nil {
		t.Fatalf("NewAPIClient() failed: %v", err)
	}

	u, err := New("0.2.0",
		WithHTTPClient(apiClient),
		WithPlatform("darwin", "arm64"),
		WithEndpoints(srv.URL+"/api/latest", srv.URL+"/releases/latest", srv.URL+"/download"),
		WithURLValidators(
			func(rawURL, tag string) bool { return strings.HasSuffix(rawURL, "/releases/tag/"+tag) },
			func(rawURL, tag, name string) bool { return strings.HasSuffix(rawURL, "/download/"+tag+"/"+name) },
		),
		WithInstallDetector(func(string) (InstallInfo, error) {
			return InstallInfo{Method: MethodStandalone, ExecutablePath: "/tmp/veri"}, nil
		}),
	)
	if err != nil {
		t.Fatalf("New() failed: %v", err)
	}

	info, err := u.Check(context.Background(), "")
	if err != nil {
		t.Fatalf("Check() fallback failed: %v", err)
	}
	if !info.HasUpdate || info.LatestVersion != "0.3.0" || info.AssetSHA256 != digest {
		t.Fatalf("unexpected ReleaseInfo: %+v", info)
	}
	if tagPageHits.Load() != 0 {
		t.Fatalf("redirect fallback must inspect Location without fetching tag HTML page, hits=%d", tagPageHits.Load())
	}
}

func TestUpdaterRejectsUntrustedNoReleaseRedirect(t *testing.T) {
	t.Parallel()

	var otherHits atomic.Int32
	otherSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		otherHits.Add(1)
		if r.URL.Path == "/releases" {
			w.WriteHeader(http.StatusOK)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(otherSrv.Close)

	tests := []struct {
		name      string
		targetFor func(origin string) string
	}{
		{
			name:      "cross-origin /releases redirect",
			targetFor: func(string) string { return otherSrv.URL + "/releases" },
		},
		{
			name:      "same-host different repo /releases redirect",
			targetFor: func(origin string) string { return origin + "/other-owner/other-repo/releases" },
		},
		{
			name:      "same-repo /releases redirect with query",
			targetFor: func(origin string) string { return origin + "/maybk/veri/releases?redirect=1" },
		},
		{
			name:      "same-repo /releases redirect with fragment",
			targetFor: func(origin string) string { return origin + "/maybk/veri/releases#frag" },
		},
		{
			name: "same-repo /releases redirect with userinfo",
			targetFor: func(origin string) string {
				return strings.Replace(origin, "://", "://user:pass@", 1) + "/maybk/veri/releases"
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			var srv *httptest.Server
			srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/api/latest":
					w.WriteHeader(http.StatusForbidden)
				case "/maybk/veri/releases/latest":
					http.Redirect(w, r, tc.targetFor(srv.URL), http.StatusFound)
				case "/other-owner/other-repo/releases":
					w.WriteHeader(http.StatusOK)
				default:
					http.NotFound(w, r)
				}
			}))
			defer srv.Close()

			u, err := New("0.2.0",
				WithHTTPClient(srv.Client()),
				WithPlatform("darwin", "arm64"),
				WithEndpoints(srv.URL+"/api/latest", srv.URL+"/maybk/veri/releases/latest", srv.URL+"/download"),
				WithInstallDetector(func(string) (InstallInfo, error) {
					return InstallInfo{Method: MethodStandalone, ExecutablePath: "/tmp/veri"}, nil
				}),
			)
			if err != nil {
				t.Fatalf("New() failed: %v", err)
			}

			_, redirErr := u.fetchLatestViaRedirect(t.Context(), InstallInfo{Method: MethodStandalone})
			if se, ok := errors.AsType[*core.Error](redirErr); !ok || se.Code != core.CodeUpstreamBadResponse {
				t.Fatalf("expected CodeUpstreamBadResponse for %s, got %v", tc.name, redirErr)
			}

			_, checkErr := u.Check(t.Context(), "")
			if se, ok := errors.AsType[*core.Error](checkErr); !ok || se.Code == core.CodeNotFound || se.MsgKey == "err.update_no_release" {
				t.Fatalf("Check() must not treat %s as no published release, got %v", tc.name, checkErr)
			}
		})
	}

	t.Run("accepts same-repo clean /releases redirect as no published release", func(t *testing.T) {
		t.Parallel()

		var releasesPageHits atomic.Int32
		var srv *httptest.Server
		srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/api/latest":
				w.WriteHeader(http.StatusForbidden)
			case "/maybk/veri/releases/latest":
				http.Redirect(w, r, srv.URL+"/maybk/veri/releases", http.StatusFound)
			case "/maybk/veri/releases":
				releasesPageHits.Add(1)
				w.WriteHeader(http.StatusOK)
			default:
				http.NotFound(w, r)
			}
		}))
		defer srv.Close()

		u, err := New("0.2.0",
			WithHTTPClient(srv.Client()),
			WithPlatform("darwin", "arm64"),
			WithEndpoints(srv.URL+"/api/latest", srv.URL+"/maybk/veri/releases/latest", srv.URL+"/download"),
			WithInstallDetector(func(string) (InstallInfo, error) {
				return InstallInfo{Method: MethodStandalone, ExecutablePath: "/tmp/veri"}, nil
			}),
		)
		if err != nil {
			t.Fatalf("New() failed: %v", err)
		}

		_, checkErr := u.Check(t.Context(), "")
		if se, ok := errors.AsType[*core.Error](checkErr); !ok || se.Code != core.CodeNotFound || se.MsgKey != "err.update_no_release" {
			t.Fatalf("expected errNoPublishedRelease for clean same-repo /releases redirect, got %v", checkErr)
		}
		if releasesPageHits.Load() != 0 {
			t.Fatalf("expected zero follow-up requests to /releases page, got %d", releasesPageHits.Load())
		}
	})

	t.Run("rejects non-redirect 200 and missing Location header", func(t *testing.T) {
		t.Parallel()

		for _, tc := range []struct {
			name     string
			status   int
			wantCode core.Code
		}{
			{name: "non-redirect 200", status: http.StatusOK, wantCode: core.CodeUpstreamUnavailable},
			{name: "302 missing Location", status: http.StatusFound, wantCode: core.CodeUpstreamBadResponse},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.URL.Path == "/maybk/veri/releases/latest" {
						w.WriteHeader(tc.status)
						return
					}
					http.NotFound(w, r)
				}))
				defer srv.Close()

				u, err := New("0.2.0",
					WithHTTPClient(srv.Client()),
					WithPlatform("darwin", "arm64"),
					WithEndpoints(srv.URL+"/api/latest", srv.URL+"/maybk/veri/releases/latest", srv.URL+"/download"),
				)
				if err != nil {
					t.Fatalf("New() failed: %v", err)
				}
				_, redirErr := u.fetchLatestViaRedirect(t.Context(), InstallInfo{Method: MethodStandalone})
				if se, ok := errors.AsType[*core.Error](redirErr); !ok || se.Code != tc.wantCode {
					t.Fatalf("expected %s, got %v", tc.wantCode, redirErr)
				}
			})
		}
	})

	t.Run("rejects HTTPS-to-HTTP downgrade redirect", func(t *testing.T) {
		t.Parallel()

		stub := roundTripDoer(func(req *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusFound,
				Header:     http.Header{"Location": []string{"http://github.com/maybk/veri/releases/tag/v0.3.0"}},
				Body:       http.NoBody,
				Request:    req,
			}, nil
		})
		u, err := New("0.2.0",
			WithHTTPClient(stub),
			WithPlatform("darwin", "arm64"),
		)
		if err != nil {
			t.Fatalf("New() failed: %v", err)
		}
		_, redirErr := u.fetchLatestViaRedirect(t.Context(), InstallInfo{Method: MethodStandalone})
		if se, ok := errors.AsType[*core.Error](redirErr); !ok || se.Code != core.CodeUpstreamBadResponse {
			t.Fatalf("expected CodeUpstreamBadResponse on HTTPS downgrade, got %v", redirErr)
		}
	})

	t.Cleanup(func() {
		if otherHits.Load() != 0 {
			t.Errorf("redirect fallback must never issue requests to cross-origin target, hits=%d", otherHits.Load())
		}
	})
}

func TestProgressAndResultOmitZeroJSON(t *testing.T) {
	t.Parallel()

	pRaw, err := json.Marshal(Progress{Stage: StageChecking})
	if err != nil {
		t.Fatalf("marshal Progress: %v", err)
	}
	if string(pRaw) != `{"stage":"checking"}` {
		t.Fatalf("expected zero numeric progress fields to be omitted under json/v2 omitzero, got %s", pRaw)
	}

	rRaw, err := json.Marshal(ApplyResult{
		CurrentVersion: "0.1.0",
		TargetVersion:  "0.1.0",
		Tag:            "v0.1.0",
		AlreadyLatest:  true,
		InstallMethod:  MethodStandalone,
	})
	if err != nil {
		t.Fatalf("marshal ApplyResult: %v", err)
	}
	if strings.Contains(string(rRaw), "downloaded_bytes") {
		t.Fatalf("expected zero downloaded_bytes to be omitted, got %s", rRaw)
	}
}

type errHTTPDoer struct{ err error }

func (d errHTTPDoer) Do(*http.Request) (*http.Response, error) { return nil, d.err }

type roundTripDoer func(*http.Request) (*http.Response, error)

func (fn roundTripDoer) Do(req *http.Request) (*http.Response, error) { return fn(req) }

func TestUpdaterRedactsProxyCredentialsInTransportErrors(t *testing.T) {
	t.Parallel()

	u, err := New("0.1.0",
		WithProxyURL("socks5://proxyadmin:UpdateProxySecret99@127.0.0.1:1080"),
		WithHTTPClient(errHTTPDoer{
			err: errors.New("proxyconnect tcp: socks5://proxyadmin:UpdateProxySecret99@127.0.0.1:1080 Proxy-Authorization: Basic dXNlcjpwYXNzMTIz"),
		}),
		WithInstallDetector(func(string) (InstallInfo, error) {
			return InstallInfo{Method: MethodStandalone, ExecutablePath: "/tmp/veri"}, nil
		}),
	)
	if err != nil {
		t.Fatalf("New() failed: %v", err)
	}

	_, checkErr := u.Check(t.Context(), "")
	if checkErr == nil {
		t.Fatal("expected Check() transport error")
	}
	se := core.AsError(checkErr)
	combined := se.Error()
	if se.Cause != nil {
		combined += " | " + se.Cause.Error()
	}
	for _, leaked := range []string{"UpdateProxySecret99", "proxyadmin:", "dXNlcjpwYXNzMTIz"} {
		if strings.Contains(combined, leaked) {
			t.Fatalf("update error leaked %q: %s", leaked, combined)
		}
	}
}
