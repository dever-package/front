package integration_test

import (
	"context"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"testing"

	frontmodel "github.com/dever-package/front/model"
	"github.com/dever-package/front/service/upload/provider"
)

func TestUploadDownloadQiniuRedirect(t *testing.T) {
	driver, err := provider.Resolve("qiniu")
	if err != nil {
		t.Fatal(err)
	}
	input := provider.OpenInput{
		File: provider.File{
			Path:        "old-key.mp4",
			ProviderKey: "书籍/交流课.mp4",
			Storage:     frontmodel.UploadStorage{Domain: "https://cdn.example.test"},
		},
		Name: "《稻草人》交流课.mp4",
	}
	preview, err := provider.Open(context.Background(), driver, input)
	if err != nil {
		t.Fatal(err)
	}
	if preview.Redirect != "https://cdn.example.test/"+provider.EscapeObjectKeyPath(input.File.ProviderKey) {
		t.Fatalf("preview URL changed: %q", preview.Redirect)
	}
	input.Download = true
	download, err := provider.Open(context.Background(), driver, input)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := url.Parse(download.Redirect)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Query().Get("attname") != input.Name {
		t.Fatalf("download filename = %q", parsed.Query().Get("attname"))
	}
	if download.Stream != nil || download.LocalPath != "" || parsed.Host != "cdn.example.test" {
		t.Fatal("Qiniu file bytes must remain a direct CDN redirect")
	}
}

func TestUploadDownloadLocalDisposition(t *testing.T) {
	driver, err := provider.Resolve("local")
	if err != nil {
		t.Fatal(err)
	}
	for _, download := range []bool{false, true} {
		input := provider.OpenInput{
			File:     provider.File{Path: "book/file.pdf"},
			Name:     `C:\temporary\《稻草人》课件.pdf`,
			Download: download,
		}
		result, err := provider.Open(context.Background(), driver, input)
		if err != nil {
			t.Fatal(err)
		}
		if result.LocalPath == "" {
			t.Fatal("local file no longer uses native file serving")
		}
		if !download {
			if result.Header.Get("Content-Disposition") != "" {
				t.Fatal("local preview headers changed")
			}
			continue
		}
		assertUploadDisposition(t, result.Header, "attachment", "《稻草人》课件.pdf")
	}
}

func TestUploadDownloadStreamPreservesRangeAndPreview(t *testing.T) {
	for _, download := range []bool{false, true} {
		driver := &downloadStreamDriver{}
		result, err := provider.Open(context.Background(), driver, provider.OpenInput{
			Name: "交流课.mp4", Mime: "video/mp4", Range: "bytes=10-19", Download: download,
		})
		if err != nil {
			t.Fatal(err)
		}
		defer result.Stream.Close()
		disposition := "inline"
		if download {
			disposition = "attachment"
		}
		assertUploadDisposition(t, result.Header, disposition, "交流课.mp4")
		if driver.input.Range != "bytes=10-19" || result.StatusCode != http.StatusPartialContent ||
			result.ContentLength != 10 || result.Header.Get("Content-Range") != "bytes 10-19/100" {
			t.Fatal("stream range handling changed")
		}
		if result.Header.Get("Content-Type") != "video/mp4" {
			t.Fatal("stored MIME no longer supplements generic upstream MIME")
		}
	}
}

func assertUploadDisposition(t *testing.T, header http.Header, wantType, wantName string) {
	t.Helper()
	disposition, params, err := mime.ParseMediaType(header.Get("Content-Disposition"))
	if err != nil || disposition != wantType || params["filename"] != wantName {
		t.Fatalf("Content-Disposition = %q, error = %v", header.Get("Content-Disposition"), err)
	}
}

// Only the external storage response is replaced; provider.Open remains real.
type downloadStreamDriver struct{ input provider.OpenInput }

func (*downloadStreamDriver) Save(context.Context, provider.SaveInput) error { return nil }
func (*downloadStreamDriver) InitDirect(context.Context, provider.Rule, provider.Session) (*provider.DirectInitResult, error) {
	return nil, nil
}
func (*downloadStreamDriver) ResolveOpen(context.Context, provider.File) (*provider.OpenTarget, error) {
	panic("stream-capable driver must use ResolveOpenWithResult")
}
func (*downloadStreamDriver) ResolvePublicURL(provider.File) string { return "" }
func (driver *downloadStreamDriver) ResolveOpenWithResult(_ context.Context, input provider.OpenInput) (*provider.OpenResult, error) {
	driver.input = input
	return &provider.OpenResult{
		Stream: io.NopCloser(strings.NewReader("0123456789")), StatusCode: http.StatusPartialContent,
		ContentLength: 10,
		Header:        http.Header{"Content-Type": {"application/octet-stream"}, "Content-Range": {"bytes 10-19/100"}},
	}, nil
}
