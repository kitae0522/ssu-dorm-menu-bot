package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kitae0522/ssu-dorm-menu-bot/internal/menu"
)

const sampleMenuPage = `
<html>
  <body>
    <table class="boxstyle02">
      <tbody>
        <tr>
          <th><a href="javascript:viewContent('2026-09-07');">2026-09-07 (월)</a></th>
          <td>미운영</td>
          <td>김치찌개<br />쌀밥</td>
          <td>된장찌개<br />계란말이</td>
          <td class="end"></td>
        </tr>
      </tbody>
    </table>
  </body>
</html>`

func TestRunSkipsWriteWhenMenuUnchanged(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(sampleMenuPage))
	}))
	t.Cleanup(server.Close)

	path := filepath.Join(t.TempDir(), "menus.json")
	existing := menu.Store{
		SourceURL: "https://example.com/old",
		FetchedAt: "2026-09-07T06:00:00+09:00",
		WeekStart: "2026-09-07",
		Days: []menu.Day{{
			Date:    "2026-09-07",
			Weekday: "월",
			Meals: menu.Meals{
				Breakfast: []string{"미운영"},
				Lunch:     []string{"김치찌개", "쌀밥"},
				Dinner:    []string{"된장찌개", "계란말이"},
				LateNight: nil,
			},
		}},
	}
	if err := menu.Save(path, existing); err != nil {
		t.Fatalf("Save returned error: %v", err)
	}

	var out bytes.Buffer
	if err := run([]string{"-output", path, "-url", server.URL, "-timeout", "5s"}, &out); err != nil {
		t.Fatalf("run returned error: %v", err)
	}
	if !strings.Contains(out.String(), "no menu changes") {
		t.Fatalf("output = %q, want skip message", out.String())
	}

	got, err := menu.Load(path)
	if err != nil {
		t.Fatalf("Load returned error: %v", err)
	}
	if got.FetchedAt != existing.FetchedAt {
		t.Fatalf("FetchedAt = %q, want unchanged %q", got.FetchedAt, existing.FetchedAt)
	}
}

func TestRunWritesWhenMenuChanges(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(sampleMenuPage))
	}))
	t.Cleanup(server.Close)

	path := filepath.Join(t.TempDir(), "menus.json")
	existing := menu.Store{
		SourceURL: "https://example.com/old",
		FetchedAt: "2026-08-31T06:00:00+09:00",
		WeekStart: "2026-08-31",
		Days: []menu.Day{{
			Date:    "2026-08-31",
			Weekday: "월",
			Meals:   menu.Meals{Lunch: []string{"지난주메뉴"}},
		}},
	}
	if err := menu.Save(path, existing); err != nil {
		t.Fatalf("Save returned error: %v", err)
	}

	var out bytes.Buffer
	if err := run([]string{"-output", path, "-url", server.URL, "-timeout", "5s"}, &out); err != nil {
		t.Fatalf("run returned error: %v", err)
	}
	if !strings.Contains(out.String(), "wrote") {
		t.Fatalf("output = %q, want write message", out.String())
	}

	got, err := menu.Load(path)
	if err != nil {
		t.Fatalf("Load returned error: %v", err)
	}
	if got.WeekStart != "2026-09-07" {
		t.Fatalf("WeekStart = %q, want 2026-09-07", got.WeekStart)
	}
	if got.FetchedAt == existing.FetchedAt {
		t.Fatal("expected fetched_at to be updated")
	}
	if _, err := time.Parse(time.RFC3339, got.FetchedAt); err != nil {
		t.Fatalf("fetched_at %q is not RFC3339: %v", got.FetchedAt, err)
	}
}

func telegramRecorder(t *testing.T, statusCode int) (*httptest.Server, *string) {
	t.Helper()

	sent := new(string)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Errorf("ParseForm: %v", err)
		}
		*sent = r.FormValue("text")
		if statusCode != http.StatusOK {
			w.WriteHeader(statusCode)
			return
		}
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	t.Cleanup(server.Close)
	t.Setenv("TELEGRAM_BOT_TOKEN", "token")
	t.Setenv("TELEGRAM_CHAT_ID", "chat")

	return server, sent
}

func TestRunNotifyFailureSendsReasonWithoutCrawling(t *testing.T) {
	menuServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("notify-failure must not crawl the menu page")
	}))
	t.Cleanup(menuServer.Close)
	telegramServer, sent := telegramRecorder(t, http.StatusOK)

	args := []string{
		"-url", menuServer.URL,
		"-telegram-base-url", telegramServer.URL,
		"-notify-failure", "Surfshark VPN proxy is unhealthy after 180s",
	}
	if err := run(args, io.Discard); err != nil {
		t.Fatalf("run returned error: %v", err)
	}

	for _, want := range []string{
		"❌ 식단 크롤링 실패",
		"🌐 source: https://ssudorm.ssu.ac.kr/",
		"🧾 reason: Surfshark VPN proxy is unhealthy after 180s",
	} {
		if !strings.Contains(*sent, want) {
			t.Errorf("message %q is missing %q", *sent, want)
		}
	}
}

func TestRunNotifyFailureReturnsTelegramError(t *testing.T) {
	telegramServer, _ := telegramRecorder(t, http.StatusInternalServerError)

	args := []string{"-telegram-base-url", telegramServer.URL, "-notify-failure", "Surfshark VPN proxy is not running"}
	err := run(args, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "status 500 Internal Server Error") {
		t.Fatalf("run error = %v, want a Telegram status 500 error", err)
	}
}

func TestRunNotifySendsCrawlSuccess(t *testing.T) {
	menuServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(sampleMenuPage))
	}))
	t.Cleanup(menuServer.Close)
	telegramServer, sent := telegramRecorder(t, http.StatusOK)

	args := []string{
		"-output", filepath.Join(t.TempDir(), "menus.json"),
		"-url", menuServer.URL,
		"-telegram-base-url", telegramServer.URL,
		"-notify",
	}
	if err := run(args, io.Discard); err != nil {
		t.Fatalf("run returned error: %v", err)
	}
	if !strings.Contains(*sent, "✅ 식단 크롤링 완료") {
		t.Fatalf("message %q is missing the crawl success title", *sent)
	}
}

func TestRunNotifySendsCrawlFailure(t *testing.T) {
	body, err := os.ReadFile("../../testdata/maintenance_page.html")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	menuServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=euc-kr")
		_, _ = w.Write(body)
	}))
	t.Cleanup(menuServer.Close)
	telegramServer, sent := telegramRecorder(t, http.StatusOK)

	args := []string{
		"-output", filepath.Join(t.TempDir(), "menus.json"),
		"-url", menuServer.URL,
		"-telegram-base-url", telegramServer.URL,
		"-notify",
	}
	err = run(args, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "hosting maintenance page") {
		t.Fatalf("run error = %v, want the maintenance page error", err)
	}
	for _, want := range []string{
		"❌ 식단 크롤링 실패",
		"🧾 reason: dorm site served its hosting maintenance page",
	} {
		if !strings.Contains(*sent, want) {
			t.Errorf("message %q is missing %q", *sent, want)
		}
	}
}
