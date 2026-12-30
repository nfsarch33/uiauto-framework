package uiauto

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
)

func TestBrowserAgent(t *testing.T) {
	requireChrome(t)
	skipWithoutBrowser(t)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`<!DOCTYPE html><html><head><title>Test</title></head><body><h1 id='title'>Hello World</h1><input type='text' id='input'><button id='btn'>Click</button></body></html>`))
	}))
	defer ts.Close()

	agent, err := NewBrowserAgent(true)
	if err != nil {
		t.Skipf("Skipping test, could not start browser: %v", err)
	}
	defer agent.Close()

	err = agent.Navigate(ts.URL)
	if err != nil {
		t.Fatalf("Failed to navigate: %v", err)
	}

	html, err := agent.CaptureDOM()
	if err != nil {
		t.Fatalf("Failed to capture DOM: %v", err)
	}
	if !strings.Contains(html, "Hello World") {
		t.Errorf("DOM does not contain expected text")
	}

	screenshot, err := agent.CaptureScreenshot()
	if err != nil {
		t.Fatalf("Failed to capture screenshot: %v", err)
	}
	if len(screenshot) == 0 {
		t.Errorf("Screenshot is empty")
	}
}

func TestBrowserAgent_ClickAndTypeFallbacks(t *testing.T) {
	requireChrome(t)
	skipWithoutBrowser(t)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`<!DOCTYPE html><html><body>
			<input id="name" />
			<button id="submit" onclick="document.querySelector('#result').textContent = document.querySelector('#name').value">Submit</button>
			<p id="result"></p>
		</body></html>`))
	}))
	defer ts.Close()

	agent, err := NewBrowserAgent(true)
	if err != nil {
		t.Skipf("Skipping test, could not start browser: %v", err)
	}
	defer agent.Close()

	if err := agent.Navigate(ts.URL); err != nil {
		t.Fatalf("navigate: %v", err)
	}
	if err := agent.Type("#name", "Ada Lovelace"); err != nil {
		t.Fatalf("type: %v", err)
	}
	if err := agent.Click("#submit"); err != nil {
		t.Fatalf("click: %v", err)
	}
	var got string
	if err := agent.Evaluate(`document.querySelector("#result").textContent`, &got); err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	if got != "Ada Lovelace" {
		t.Fatalf("result text = %q", got)
	}
}

func TestNewBrowserAgentWithRemote_UnreachableURL(t *testing.T) {
	requireChrome(t)
	_, err := NewBrowserAgentWithRemote("http://127.0.0.1:19999")
	if err == nil {
		t.Fatal("expected error for unreachable debug URL")
	}
}

// pageTargetIDs lists the page targets of a Chrome over its HTTP endpoint.
func pageTargetIDs(t *testing.T, debugURL string) []string {
	t.Helper()
	resp, err := http.Get(debugURL + "/json")
	if err != nil {
		t.Fatalf("GET /json: %v", err)
	}
	defer resp.Body.Close()
	var targets []struct {
		ID   string `json:"id"`
		Type string `json:"type"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&targets); err != nil {
		t.Fatalf("decode /json: %v", err)
	}
	var ids []string
	for _, target := range targets {
		if target.Type == "page" {
			ids = append(ids, target.ID)
		}
	}
	return ids
}

// closePages closes every page target over the HTTP endpoint, drained so no
// connection outlives the row (the package's leak check reads them).
func closePages(t *testing.T, debugURL string) {
	t.Helper()
	for _, id := range pageTargetIDs(t, debugURL) {
		resp, err := http.Get(debugURL + "/json/close/" + id)
		if err != nil {
			t.Fatalf("close %s: %v", id, err)
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
	}
}

// settlePages reads the page targets after a Close, late enough that the
// close chromedp makes on cancel (asynchronous) has landed: a list read
// right after Close() can precede it and pass a row for the wrong reason.
func settlePages(t *testing.T, debugURL string) []string {
	t.Helper()
	time.Sleep(1500 * time.Millisecond)
	return pageTargetIDs(t, debugURL)
}

// startThrowawayChrome runs the agent's own headless Chrome on a private
// debug port (never a shared browser) and answers its http debug URL. The
// caller stops it with the returned func.
func startThrowawayChrome(t *testing.T) (string, func()) {
	t.Helper()
	chrome := ResolveChromePath()
	if chrome == "" {
		t.Skip("no Chromium found (HLXN_CHROME_PATH or the Playwright cache); skipping the live row")
	}
	dir, err := os.MkdirTemp("", "uiauto-chrome-")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	cmd := exec.CommandContext(ctx, chrome,
		"--headless=new", "--disable-gpu", "--no-sandbox", "--no-first-run", "--no-default-browser-check",
		"--remote-debugging-port=0", "--user-data-dir="+dir, "about:blank")
	if err := cmd.Start(); err != nil {
		cancel()
		_ = os.RemoveAll(dir)
		t.Skipf("could not start Chromium: %v", err)
	}
	stop := func() {
		// A quiet exit first (its helpers flush the profile), then a kill;
		// the profile is removed once they are done with it. The row's HTTP
		// calls ride the default transport: its idle connections to the
		// throwaway Chrome must not outlive the row (the package's leak
		// check reads them).
		_ = cmd.Process.Signal(os.Interrupt)
		done := make(chan struct{})
		go func() {
			_ = cmd.Wait()
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			_ = cmd.Process.Kill()
			<-done
		}
		cancel()
		http.DefaultTransport.(*http.Transport).CloseIdleConnections()
		for i := 0; i < 40; i++ {
			if os.RemoveAll(dir) == nil {
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
	// Chrome writes the port it picked into its profile directory.
	var port []byte
	for i := 0; i < 100 && len(port) == 0; i++ {
		port, _ = os.ReadFile(filepath.Join(dir, "DevToolsActivePort"))
		time.Sleep(100 * time.Millisecond)
	}
	if len(port) == 0 {
		stop()
		t.Fatal("Chromium wrote no DevToolsActivePort file")
	}
	return "http://127.0.0.1:" + strings.SplitN(string(port), "\n", 2)[0], stop
}

// Live, on the agent's own throwaway headless Chrome: on an empty Chrome the
// session's one tab is closed again after a run that timed out. No tab is
// opened before the attach, so nothing of the agent's is left behind. Mutant
// this kills: the constructor asking chromedp to detach on cancel instead of
// closing.
func TestRemoteAgentLiveClosesTheTabItOpened(t *testing.T) {
	debugURL, stop := startThrowawayChrome(t)
	defer stop()

	// An empty Chrome: the state the blank page used to be made for.
	closePages(t, debugURL)
	for i := 0; i < 50 && len(pageTargetIDs(t, debugURL)) > 0; i++ {
		time.Sleep(100 * time.Millisecond)
	}
	if got := pageTargetIDs(t, debugURL); len(got) != 0 {
		t.Fatalf("the throwaway Chrome still lists %v; the empty state could not be reached", got)
	}

	agent, err := NewBrowserAgentWithRemote(debugURL)
	if err != nil {
		t.Fatalf("NewBrowserAgentWithRemote: %v", err)
	}
	if got := pageTargetIDs(t, debugURL); len(got) != 1 {
		t.Fatalf("after the attach the Chrome lists %d pages (%v), want the session's one tab", len(got), got)
	}
	timed, timedCancel := context.WithTimeout(agent.ctx, time.Nanosecond)
	defer timedCancel()
	if _, err := chromedp.Run(timed, chromedp.Sleep(time.Second)); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("a run past the deadline should read DeadlineExceeded, got %v", err)
	}
	agent.Close()
	if got := settlePages(t, debugURL); len(got) != 0 {
		t.Fatalf("after Close the Chrome lists %v, want none: the session's tab was left behind", got)
	}
}

// Live: a tab that was already open is not the agent's to close. The session
// opens a tab of its own beside it and closes only that one. Mutant this
// kills: a constructor that attaches to the first page target instead.
func TestRemoteAgentLiveLeavesAPreExistingTab(t *testing.T) {
	debugURL, stop := startThrowawayChrome(t)
	defer stop()

	before := pageTargetIDs(t, debugURL)
	if len(before) != 1 {
		t.Fatalf("a fresh Chrome lists %d pages, want its one start page", len(before))
	}
	agent, err := NewBrowserAgentWithRemote(debugURL)
	if err != nil {
		t.Fatalf("NewBrowserAgentWithRemote: %v", err)
	}
	if got := pageTargetIDs(t, debugURL); len(got) != 2 {
		t.Fatalf("after the attach the Chrome lists %d pages (%v), want the start page and the session's tab", len(got), got)
	}
	agent.Close()
	if got := settlePages(t, debugURL); len(got) != 1 || got[0] != before[0] {
		t.Fatalf("after Close the Chrome lists %v, want the tab that was already open (%v) left as it was", got, before)
	}
}
