package server

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Diffora-dev/diffora/docs"
	"github.com/Diffora-dev/diffora/internal/ai"
	"github.com/Diffora-dev/diffora/internal/ai/ask"
	"github.com/Diffora-dev/diffora/internal/codeanalysis/scan"
	"github.com/Diffora-dev/diffora/internal/gitaccess"
	"github.com/Diffora-dev/diffora/internal/gitaccess/prurl"
	"github.com/Diffora-dev/diffora/internal/gitaccess/repo"
	"github.com/Diffora-dev/diffora/internal/home"
	"github.com/Diffora-dev/diffora/internal/llm"
	"github.com/Diffora-dev/diffora/internal/parsers"
	"github.com/Diffora-dev/diffora/internal/prcheck/filegraph"
	"github.com/Diffora-dev/diffora/internal/prcheck/match"
	"github.com/Diffora-dev/diffora/internal/route"
	"github.com/Diffora-dev/diffora/internal/server/stationedit"
	"github.com/Diffora-dev/diffora/internal/stationfile"
	"github.com/Diffora-dev/diffora/internal/stationfile/stations"
	"github.com/Diffora-dev/diffora/web/page"
)

var errPRNotFound = errors.New("pull request not found")

var (
	errNoGitHub = errors.New("GitHub is not signed in: set GH_TOKEN, for example GH_TOKEN=$(gh auth token)")
	errNoLLM    = errors.New("no LLM login: set ANTHROPIC_API_KEY, or CLAUDE_CODE_OAUTH_TOKEN from claude setup-token")
)

// job is one pull request being prepared.
type job struct {
	state string // running, notfound, failed
	step  string // what it is doing, in words for the page
	msg   string // failed: why
}

// server serves the home page and, at the same address GitHub uses
// (/owner/repo/pull/123), the map page for that pull request.
type server struct {
	cache string

	check        func(ref prurl.Ref) (private bool, err error)
	allowPrivate bool
	logins       func() error
	build        func(ref prurl.Ref, out string, step func(string)) error

	// log gets one line per request and per step of a job. Tests leave it silent.
	log *slog.Logger

	// graph reads a pull request's whole repo and returns its file-level graph.
	// A variable so tests can stand in for the parser.
	graph func(ref prurl.Ref, head string) (*filegraph.Whole, error)

	// ask answers a reviewer's question about a PR from the page's report. Nil
	// when no LLM is reachable: the page then shows no chat. A variable so tests
	// can stand in for the LLM.
	ask func(ctx context.Context, in ask.Input) (string, error)

	mu     sync.Mutex
	jobs   map[string]*job
	repos  map[string]*sync.Mutex
	graphs map[string]*graphJob
	asked  int
	graphQ chan struct{} // one whole-repo read at a time: it is the heavy part
}

const keptGraphs = 4

// graphJob is the whole-repo graph of one pull request, built the first time
// a file asks for its callers and callees.
type graphJob struct {
	state string // building, ready, failed
	w     *filegraph.Whole
	msg   string
	used  int
}

func newServer(cache string) *server {
	s := &server{cache: cache, logins: func() error { return nil }, log: slog.New(slog.NewTextHandler(io.Discard, nil)), jobs: map[string]*job{}, repos: map[string]*sync.Mutex{}, graphs: map[string]*graphJob{}, graphQ: make(chan struct{}, 1)}
	s.graph = func(ref prurl.Ref, head string) (*filegraph.Whole, error) {
		return buildWholeGraph(repoDir(cache, ref), head)
	}
	return s
}

// buildWholeGraph scans the repo at the pull request's head and resolves every
// import and call between its files. The station file is not needed: the graph
// is about files, not stations.
func buildWholeGraph(dir, head string) (*filegraph.Whole, error) {
	if parsers.New == nil {
		return nil, errors.New("this build has no code parser")
	}
	sc, err := scan.RunAt(dir, head, stations.Result{}, parsers.New())
	if err != nil {
		return nil, err
	}
	return filegraph.BuildWhole(sc.Index), nil
}

func key(ref prurl.Ref) string {
	return strings.ToLower(fmt.Sprintf("%s/%s/%d", ref.Owner, ref.Repo, ref.Number))
}

// pagePath is where the finished page for a PR is kept. Owner and repo were
// checked by prurl, so they cannot climb out of the cache folder.
func (s *server) pagePath(ref prurl.Ref) string {
	return filepath.Join(s.cache, "pages", strings.ToLower(ref.Owner), strings.ToLower(ref.Repo), fmt.Sprintf("%d.html", ref.Number))
}

func (s *server) repoLock(ref prurl.Ref) *sync.Mutex {
	s.mu.Lock()
	defer s.mu.Unlock()
	k := strings.ToLower(ref.Owner + "/" + ref.Repo)
	if s.repos[k] == nil {
		s.repos[k] = &sync.Mutex{}
	}
	return s.repos[k]
}

// handler routes by hand: the PR addresses are GitHub's own, and ServeMux would
// reject them next to the status address as overlapping patterns.
func (s *server) handler() http.Handler { return s.logged(localOnly(s.route())) }

// statusWriter remembers the status code a handler sent.
type statusWriter struct {
	http.ResponseWriter
	code int
}

func (w *statusWriter) WriteHeader(c int) { w.code = c; w.ResponseWriter.WriteHeader(c) }

// logged writes one line per request. The status poll is logged at debug level
// so a page that is opening does not fill the log with one line a second.
func (s *server) logged(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w, code: http.StatusOK}
		next.ServeHTTP(sw, r)
		level := slog.LevelInfo
		if strings.HasPrefix(r.URL.Path, "/api/status/") {
			level = slog.LevelDebug
		}
		s.log.Log(r.Context(), level, "request", "method", r.Method, "path", r.URL.Path, "status", sw.code, "ms", time.Since(start).Milliseconds(), "remote", r.RemoteAddr)
	})
}

func (s *server) route() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		if r.Method == http.MethodPost && strings.HasPrefix(p, "/api/edit/") {
			s.edit(w, r)
			return
		}
		if r.Method == http.MethodPost && strings.HasPrefix(p, "/api/ask/") {
			s.askPR(w, r)
			return
		}
		served := func(ref prurl.Ref) bool {
			_, err := os.Stat(s.pagePath(ref))
			return err == nil
		}
		if strings.HasPrefix(p, commentsPath) {
			handleComments(w, r, served)
			return
		}
		if strings.HasPrefix(p, mergePath) {
			handleMerge(w, r, served)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		switch {
		case p == "/":
			s.writeHome(w, http.StatusOK, home.State{Mode: home.ModeHome})
		case p == "/docs" || p == "/llms.txt" || p == "/llms-full.txt" || strings.HasPrefix(p, "/docs/"):
			if s.serveDocs(w, r) {
				return
			}
			s.writeHome(w, http.StatusNotFound, home.State{Mode: home.ModeFailed, Message: "that page is not in the docs"})
		case p == page.CapabilitiesPath:
			// edits land in this server's clone; there is no undo across page builds here
			page.ServeCapabilities(w, page.Capabilities{Edit: true, Assign: true, Files: true, Graph: true, Comments: true, Extra: map[string]bool{"ask": s.ask != nil, "merge": true}})
		case strings.HasPrefix(p, "/api/status/"):
			s.status(w, r)
		case strings.HasPrefix(p, "/api/file/"):
			s.file(w, r)
		case strings.HasPrefix(p, "/api/graph/"):
			s.fileGraph(w, r)
		default:
			if _, err := prurl.Parse("github.com" + p); err != nil {
				s.writeHome(w, http.StatusNotFound, home.State{Mode: home.ModeFailed, Message: err.Error()})
				return
			}
			s.view(w, r)
		}
	})
}

// serveDocs answers the documentation addresses: /docs, /docs/<page>,
// /docs/<page>.md, /llms.txt and /llms-full.txt. It reports false for an
// address that is not a published page.
func (s *server) serveDocs(w http.ResponseWriter, r *http.Request) bool {
	p := r.URL.Path
	base := "http://" + r.Host
	if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
		base = "https://" + r.Host
	}
	text := func(b []byte) bool {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Write(b)
		return true
	}
	switch {
	case p == "/docs" || p == "/docs/":
		http.Redirect(w, r, "/docs/"+docs.Pages[0].Slug, http.StatusFound)
		return true
	case p == "/llms.txt":
		return text(docs.LLMS(base))
	case p == "/llms-full.txt":
		return text(docs.LLMSFull(base))
	}
	slug := strings.TrimPrefix(p, "/docs/")
	if name, ok := strings.CutSuffix(slug, ".md"); ok {
		md, ok := docs.Markdown(name)
		if !ok {
			return false
		}
		w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
		w.Write(md)
		return true
	}
	b, ok := docs.Render(slug)
	if !ok {
		return false
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write(b)
	return true
}

func (s *server) writeHome(w http.ResponseWriter, code int, st home.State) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	w.Write(home.Render(st))
}

func (s *server) view(w http.ResponseWriter, r *http.Request) {
	ref, err := prurl.Parse("github.com" + r.URL.Path)
	if err != nil {
		s.writeHome(w, http.StatusNotFound, home.State{Mode: home.ModeFailed, Message: err.Error()})
		return
	}
	// GitHub tabs Diffora has no view for (checks, commits) open the PR itself.
	if want := ref.Path(); strings.TrimRight(r.URL.Path, "/") != want {
		http.Redirect(w, r, want, http.StatusFound)
		return
	}
	k, page := key(ref), s.pagePath(ref)

	if r.URL.Query().Get("refresh") == "1" {
		os.Remove(page)
		http.Redirect(w, r, ref.Path(), http.StatusFound)
		return
	}
	if _, err := os.Stat(page); err == nil {
		w.Header().Set("Cache-Control", "no-store")
		http.ServeFile(w, r, page)
		return
	}

	s.mu.Lock()
	j := s.jobs[k]
	if j != nil && j.state != "running" {
		// Show the outcome once; the next visit tries again.
		delete(s.jobs, k)
		s.mu.Unlock()
		mode := home.ModeFailed
		code := http.StatusInternalServerError
		if j.state == "notfound" {
			mode, code = home.ModeNotFound, http.StatusNotFound
		}
		s.writeHome(w, code, home.State{Mode: mode, URL: ref.GitHubURL(), Message: j.msg})
		return
	}
	if j == nil {
		j = &job{state: "running", step: "Checking the pull request on GitHub"}
		s.jobs[k] = j
		go s.run(ref, k, j)
	}
	s.mu.Unlock()
	s.writeHome(w, http.StatusOK, home.State{Mode: home.ModeOpening, URL: ref.GitHubURL(), Poll: fmt.Sprintf("/api/status/%s/%s/%d", ref.Owner, ref.Repo, ref.Number)})
}

// pageReport reads the report back out of a finished page.
func pageReport(path string) (match.Report, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return match.Report{}, err
	}
	return page.Read(b)
}

// localOnly answers only requests addressed to this server: Host must be the
// address the connection came in on, or a loopback name, with that port. A site
// that points its own name at 127.0.0.1 (DNS rebinding) sends that name as Host
// and is refused, which is what lets sameOrigin trust Host.
func localOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !addressedHere(r) {
			http.Error(w, "diffora answers only at its own address, such as 127.0.0.1 or localhost", http.StatusMisdirectedRequest)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func addressedHere(r *http.Request) bool {
	la, ok := r.Context().Value(http.LocalAddrContextKey).(net.Addr)
	if !ok {
		return false
	}
	lhost, lport, err := net.SplitHostPort(la.String())
	if err != nil {
		return false
	}
	host, port, err := net.SplitHostPort(r.Host)
	if err != nil {
		host, port = r.Host, "80"
	}
	if port != lport {
		return false
	}
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && (ip.IsLoopback() || ip.Equal(net.ParseIP(lhost)))
}

// sameOrigin lets a write through only when the page that sent it was served by
// this server, so another site cannot make your browser edit a review here.
// It trusts Host because localOnly has checked it.
func sameOrigin(r *http.Request) bool {
	o := r.Header.Get("Origin")
	if o == "" {
		return r.Header.Get("Sec-Fetch-Site") == "same-origin"
	}
	u, err := url.Parse(o)
	return err == nil && u.Host == r.Host
}

// askPR answers a reviewer's question about a PR that has been opened.
//
//	POST /api/ask/<owner>/<repo>/<number>   {"messages": [{"role": "user", "content": "..."}]}  ->  {"reply": "..."}
func (s *server) askPR(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/api/ask/"), "/")
	if len(parts) != 3 || !sameOrigin(r) {
		http.Error(w, "bad ask address", http.StatusBadRequest)
		return
	}
	ref, err := prurl.Parse(fmt.Sprintf("github.com/%s/%s/pull/%s", parts[0], parts[1], parts[2]))
	if err != nil {
		http.Error(w, "bad ask address", http.StatusBadRequest)
		return
	}
	if s.ask == nil {
		http.Error(w, "no LLM is available to answer", http.StatusNotImplemented)
		return
	}
	rep, err := pageReport(s.pagePath(ref))
	if err != nil {
		http.Error(w, "this pull request has not been opened", http.StatusNotFound)
		return
	}
	var body struct {
		Messages []ask.Message `json:"messages"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&body); err != nil {
		http.Error(w, "bad request body", http.StatusBadRequest)
		return
	}
	if _, err := ask.Clean(body.Messages); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	began := time.Now()
	reply, err := s.ask(ctx, ask.Input{Report: rep, Stations: s.stationMap(ref), Messages: body.Messages})
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if err != nil {
		s.log.Warn("ask failed", "pr", ref.Key(), "err", err.Error())
		w.WriteHeader(http.StatusBadGateway)
		json.NewEncoder(w).Encode(map[string]string{"error": "the agent could not answer: " + err.Error()})
		return
	}
	s.log.Info("ask", "pr", ref.Key(), "seconds", int(time.Since(began).Seconds()))
	json.NewEncoder(w).Encode(map[string]string{"reply": reply})
}

// stationMap reads the repo's station file at the PR's head from the clone, so
// the agent knows which globs each station claims. Nil when it cannot be read.
func (s *server) stationMap(ref prurl.Ref) *stations.Result {
	dir := repoDir(s.cache, ref)
	src, err := repo.Show(dir, fmt.Sprintf("refs/diffora/pr/%d/head", ref.Number), stationfile.DefaultFile)
	if err != nil {
		return nil
	}
	res := stations.Check(string(src), nil)
	if len(res.Stations) == 0 {
		return nil
	}
	return &res
}

// edit saves what the author changed in the page, back into the repo's
// .diffora files, and drops the cached page so the next visit builds it again
// from them.
//
//	POST /api/edit/review/<owner>/<repo>/<number>   {"stories": [...], "review": {...}}
func (s *server) edit(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/api/edit/"), "/")
	if len(parts) != 4 || !sameOrigin(r) {
		http.Error(w, "bad edit address", http.StatusBadRequest)
		return
	}
	ref, err := prurl.Parse(fmt.Sprintf("github.com/%s/%s/pull/%s", parts[1], parts[2], parts[3]))
	if err != nil {
		http.Error(w, "bad edit address", http.StatusBadRequest)
		return
	}
	page := s.pagePath(ref)
	rep, err := pageReport(page)
	if err != nil && parts[0] == "review" {
		http.Error(w, "this pull request has not been opened", http.StatusNotFound)
		return
	}
	var msg string
	var saved stationSave
	dry := r.URL.Query().Get("dry") == "1"
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		http.Error(w, `{"error":"could not read the edit"}`, http.StatusUnprocessableEntity)
		return
	}
	mu := s.repoLock(ref)
	mu.Lock()
	defer mu.Unlock()
	switch parts[0] {
	case "review":
		dry = false
		msg, err = saveReviewIn(repoDir(s.cache, ref), ref.Number, rep, bytes.NewReader(body))
	case "stations":
		saved, err = editStationFile(repoDir(s.cache, ref), fmt.Sprintf("refs/diffora/pr/%d/head", ref.Number), stationfile.DefaultFile, bytes.NewReader(body), dry)
		msg = saved.File
	default:
		http.Error(w, "unknown edit", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if err != nil {
		s.log.Warn("edit failed", "pr", ref.Key(), "what", parts[0], "err", err.Error())
		w.WriteHeader(http.StatusUnprocessableEntity)
		json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}
	if dry {
		json.NewEncoder(w).Encode(editReply{OK: true, stationSave: saved})
		return
	}
	os.Remove(page) // the next visit builds the page again, from the files just written
	s.log.Info("edit saved", "pr", ref.Key(), "what", parts[0], "file", msg)
	saved.File = msg
	json.NewEncoder(w).Encode(editReply{OK: true, stationSave: saved})
}

// editReply is what an edit answers: the file written and, for the station
// file, the lines changed and whether git tracks it. Undo is set when the
// server can put the file back as it was.
type editReply struct {
	OK bool `json:"ok"`
	stationSave
	Undo bool `json:"undo,omitempty"`
}

func saveReviewIn(dir string, number int, rep match.Report, body io.Reader) (string, error) {
	var in struct {
		Stories []match.Story `json:"stories"`
		Review  *match.Review `json:"review"`
	}
	if err := json.NewDecoder(body).Decode(&in); err != nil {
		return "", fmt.Errorf("could not read the edit: %w", err)
	}
	m := map[string]any{"stories": in.Stories}
	if in.Review != nil {
		b, _ := json.Marshal(in.Review)
		_ = json.Unmarshal(b, &m)
		m["stories"] = in.Stories
	}
	raw, _ := json.Marshal(m)
	res, err := route.ParseSaved(string(raw), rep)
	if err != nil {
		return "", err
	}
	if res.Review != nil {
		res.Review.By = "the author"
	}
	sha, file, rel, err := route.At(dir, fmt.Sprintf("refs/diffora/pr/%d/head", number))
	if err != nil {
		return "", errors.New("the repository is not available to save into")
	}
	if err := route.Save(file, sha, rep.Base, res); err != nil {
		return "", err
	}
	return rel, nil
}

// repoDir is where the clone of a repository is kept.
func repoDir(cache string, ref prurl.Ref) string {
	return filepath.Join(cache, "repos", strings.ToLower(ref.Owner), strings.ToLower(ref.Repo))
}

// okFilePath says whether a path from the page is a plain path inside the repo.
func okFilePath(p string) bool {
	return len(p) <= 1024 && stationedit.InRepo(p)
}

// /api/file/<owner>/<repo>/<number>?path=<path in the repo>
func (s *server) file(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/api/file/"), "/")
	if len(parts) != 3 {
		http.Error(w, "bad file address", http.StatusBadRequest)
		return
	}
	ref, err := prurl.Parse(fmt.Sprintf("github.com/%s/%s/pull/%s", parts[0], parts[1], parts[2]))
	path := r.URL.Query().Get("path")
	if err != nil || !okFilePath(path) {
		http.Error(w, "bad file address", http.StatusBadRequest)
		return
	}
	if _, err := os.Stat(s.pagePath(ref)); err != nil {
		http.Error(w, "this pull request has not been opened", http.StatusNotFound)
		return
	}
	blobs, err := repo.ReadFiles(repoDir(s.cache, ref), fmt.Sprintf("refs/diffora/pr/%d/head", ref.Number), []string{path})
	if err != nil {
		s.log.Warn("file read failed", "pr", ref.Key(), "path", path, "err", err.Error())
		http.Error(w, "could not read the file", http.StatusInternalServerError)
		return
	}
	b, ok := blobs[path]
	switch {
	case !ok:
		http.Error(w, "no such file", http.StatusNotFound)
	case len(b) > filegraph.MaxFile:
		http.Error(w, "file too large", http.StatusRequestEntityTooLarge)
	case bytes.IndexByte(b, 0) >= 0:
		http.Error(w, "binary file", http.StatusUnsupportedMediaType)
	default:
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Write([]byte(strings.ToValidUTF8(string(b), "\ufffd")))
	}
}

// fileGraph gives the files that use one file and the files it uses, for any
// file of an opened pull request. The graph of the whole repo is built the
// first time anyone asks (in the background; the answer is 202 until then) and
// kept in memory, so every later file is instant.
// /api/graph/<owner>/<repo>/<number>?path=<path in the repo>
func (s *server) fileGraph(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/api/graph/"), "/")
	if len(parts) != 3 {
		http.Error(w, "bad graph address", http.StatusBadRequest)
		return
	}
	ref, err := prurl.Parse(fmt.Sprintf("github.com/%s/%s/pull/%s", parts[0], parts[1], parts[2]))
	path := r.URL.Query().Get("path")
	if err != nil || !okFilePath(path) {
		http.Error(w, "bad graph address", http.StatusBadRequest)
		return
	}
	if _, err := os.Stat(s.pagePath(ref)); err != nil {
		http.Error(w, "this pull request has not been opened", http.StatusNotFound)
		return
	}
	out, err := repo.Git(repoDir(s.cache, ref), "rev-parse", "--verify", fmt.Sprintf("refs/diffora/pr/%d/head", ref.Number))
	if err != nil {
		s.log.Warn("graph head not found", "pr", ref.Key(), "err", err.Error())
		http.Error(w, "could not read the pull request", http.StatusInternalServerError)
		return
	}
	head := strings.TrimSpace(string(out))
	k := strings.ToLower(ref.Owner+"/"+ref.Repo) + "@" + head
	s.mu.Lock()
	g := s.graphs[k]
	if g == nil {
		g = &graphJob{state: "building"}
		s.graphs[k] = g
		go s.buildGraph(ref, head, g)
	}
	s.asked++
	g.used = s.asked
	state, whole, msg := g.state, g.w, g.msg
	if state == "failed" {
		delete(s.graphs, k) // the next ask tries again
	}
	s.mu.Unlock()

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	switch state {
	case "building":
		w.WriteHeader(http.StatusAccepted)
		json.NewEncoder(w).Encode(map[string]string{"state": "building"})
	case "failed":
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(map[string]string{"state": "failed", "message": msg})
	default:
		callers, callees := whole.Neighbours(path)
		json.NewEncoder(w).Encode(map[string]any{"state": "ready", "callers": callers, "callees": callees})
	}
}

func (s *server) dropOldGraph() {
	ready, oldest := 0, ""
	for k, g := range s.graphs {
		if g.state != "ready" {
			continue
		}
		ready++
		if oldest == "" || g.used < s.graphs[oldest].used {
			oldest = k
		}
	}
	if ready > keptGraphs {
		delete(s.graphs, oldest)
	}
}

func (s *server) buildGraph(ref prurl.Ref, head string, g *graphJob) {
	s.graphQ <- struct{}{}
	defer func() { <-s.graphQ }()
	start := time.Now()
	s.log.Info("graph started", "pr", ref.Key())
	w, err := s.graph(ref, head)
	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil {
		g.state, g.msg = "failed", err.Error()
		s.log.Error("graph failed", "pr", ref.Key(), "err", err.Error(), "seconds", time.Since(start).Seconds())
		return
	}
	g.state, g.w = "ready", w
	s.dropOldGraph()
	s.log.Info("graph done", "pr", ref.Key(), "edges", w.N, "seconds", time.Since(start).Seconds())
}

// status tells the opening page how far the job is.
func (s *server) status(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/api/status/"), "/")
	var ref prurl.Ref
	var err error
	if len(parts) != 3 {
		err = errors.New("bad status address")
	} else {
		ref, err = prurl.Parse(fmt.Sprintf("github.com/%s/%s/pull/%s", parts[0], parts[1], parts[2]))
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]string{"state": "failed", "step": err.Error()})
		return
	}
	if _, err := os.Stat(s.pagePath(ref)); err == nil {
		json.NewEncoder(w).Encode(map[string]string{"state": "done"})
		return
	}
	s.mu.Lock()
	j := s.jobs[key(ref)]
	var out map[string]string
	if j == nil {
		out = map[string]string{"state": "failed", "step": "This pull request is not being prepared. Reload to try again."}
	} else {
		out = map[string]string{"state": j.state, "step": j.step, "message": j.msg}
	}
	s.mu.Unlock()
	json.NewEncoder(w).Encode(out)
}

func (s *server) setStep(ref prurl.Ref, j *job, text string) {
	s.mu.Lock()
	j.step = text
	s.mu.Unlock()
	s.log.Info("job step", "pr", ref.Key(), "step", text)
}

func (s *server) finish(ref prurl.Ref, j *job, started time.Time, state, msg string) {
	s.mu.Lock()
	j.state, j.msg = state, msg
	s.mu.Unlock()
	level := slog.LevelInfo
	if state == "failed" {
		level = slog.LevelError
	}
	s.log.Log(context.Background(), level, "job "+state, "pr", ref.Key(), "seconds", int(time.Since(started).Seconds()), "reason", msg)
}

func (s *server) run(ref prurl.Ref, k string, j *job) {
	started := time.Now()
	s.log.Info("job started", "pr", ref.Key())
	if err := s.logins(); err != nil {
		s.finish(ref, j, started, "failed", err.Error())
		return
	}
	private, err := s.check(ref)
	if err == nil && private && !s.allowPrivate {
		err = errPRNotFound
	}
	if err != nil {
		if errors.Is(err, errPRNotFound) {
			s.finish(ref, j, started, "notfound", "no such pull request the server may open")
		} else {
			s.finish(ref, j, started, "failed", "Could not reach GitHub: "+err.Error())
		}
		return
	}
	page := s.pagePath(ref)
	if err := os.MkdirAll(filepath.Dir(page), 0o755); err != nil {
		s.finish(ref, j, started, "failed", err.Error())
		return
	}
	tmp := page + ".part"
	defer os.Remove(tmp)
	if err := s.build(ref, tmp, func(t string) { s.setStep(ref, j, t) }); err != nil {
		s.finish(ref, j, started, "failed", err.Error())
		return
	}
	if _, err := os.Stat(tmp); err != nil {
		s.finish(ref, j, started, "failed", "This pull request has no changed files to show.")
		return
	}
	if err := os.Rename(tmp, page); err != nil {
		s.finish(ref, j, started, "failed", err.Error())
		return
	}
	s.log.Info("job done", "pr", ref.Key(), "seconds", int(time.Since(started).Seconds()), "page", page)
	// The page file now answers the poll; drop the job so a refresh can rebuild.
	s.mu.Lock()
	delete(s.jobs, k)
	s.mu.Unlock()
}

// ---- real GitHub, git and diffora behind check and build ----

func githubCheck(ref prurl.Ref) (bool, error) {
	raw, err := gitaccess.GHRun(".", "api", fmt.Sprintf("repos/%s/%s", ref.Owner, ref.Repo), "--jq", ".private")
	if err != nil {
		return false, ghErr(err)
	}
	private := strings.TrimSpace(string(raw)) != "false"
	if _, err := gitaccess.GHRun(".", "api", fmt.Sprintf("repos/%s/%s/pulls/%d", ref.Owner, ref.Repo, ref.Number), "--jq", ".number"); err != nil {
		return false, ghErr(err)
	}
	return private, nil
}

func signedIn(needLLM bool, b llm.Model, pickErr error, claudeBin string) error {
	if _, err := gitaccess.GHRun(".", "auth", "status", "--hostname", "github.com"); err != nil {
		return errNoGitHub
	}
	return llmLogin(needLLM, b, pickErr, claudeBin)
}

func llmLogin(need bool, b llm.Model, pickErr error, claudeBin string) error {
	if !need {
		return nil
	}
	if pickErr != nil {
		return pickErr
	}
	if _, ok := b.(llm.CLI); ok && exec.Command(claudeBin, "auth", "status").Run() != nil {
		return errNoLLM
	}
	return nil
}

func ghErr(err error) error {
	m := err.Error()
	if strings.Contains(m, "404") || strings.Contains(m, "Not Found") {
		return errPRNotFound
	}
	return err
}

// lineSteps passes `diffora view`'s "diffora: ..." lines to the page as progress and
// remembers the last one, which is the reason when a build fails.
type lineSteps struct {
	mu   sync.Mutex
	buf  []byte
	step func(string)
	last string
	log  *slog.Logger // every line of build output, for finding out why a build failed
	pr   string
}

func (l *lineSteps) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.buf = append(l.buf, p...)
	for {
		i := strings.IndexByte(string(l.buf), '\n')
		if i < 0 {
			break
		}
		line := strings.TrimSpace(string(l.buf[:i]))
		l.buf = l.buf[i+1:]
		if line != "" && l.log != nil {
			if len(line) > 500 {
				line = line[:500] + "..."
			}
			l.log.Debug("build output", "pr", l.pr, "line", line)
		}
		if rest, ok := strings.CutPrefix(line, "diffora: "); ok && rest != "" {
			l.last = rest
			l.step(strings.ToUpper(rest[:1]) + rest[1:])
		}
	}
	return len(p), nil
}

// serveBuild clones the repo once (kept in the cache), then runs `diffora view`.
func serveBuild(view func(args []string, out, errw io.Writer) int, cache string, passthrough []string, lock func(prurl.Ref) *sync.Mutex, lg *slog.Logger) func(prurl.Ref, string, func(string)) error {
	return func(ref prurl.Ref, out string, step func(string)) error {
		dir := repoDir(cache, ref)
		mu := lock(ref)
		mu.Lock()
		defer mu.Unlock()
		if _, err := os.Stat(filepath.Join(dir, ".git")); err != nil {
			step("Getting the repository")
			if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
				return err
			}
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
			defer cancel()
			cmd := exec.CommandContext(ctx, "git", "clone", "--quiet", "--filter=blob:none", fmt.Sprintf("https://github.com/%s/%s.git", ref.Owner, ref.Repo), dir)
			cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
			if b, err := cmd.CombinedOutput(); err != nil {
				os.RemoveAll(dir)
				return fmt.Errorf("could not clone %s/%s: %s", ref.Owner, ref.Repo, strings.TrimSpace(string(b)))
			}
		}
		w := &lineSteps{step: step, log: lg, pr: ref.Key()}
		args := append([]string{ref.GitHubURL(), "-C", dir, "-out", out}, passthrough...)
		if code := view(args, io.Discard, w); code != 0 {
			msg := w.last
			if msg == "" {
				msg = fmt.Sprintf("diffora view stopped (exit %d)", code)
			}
			return errors.New(msg)
		}
		return nil
	}
}

// RunServe starts the web server: the home page plus a map page at every
// GitHub pull request address. view is the `diffora view` command, passed in so
// the server does not depend on the command code.
func RunServe(args []string, out, errw io.Writer, view func(args []string, out, errw io.Writer) int) int {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.SetOutput(errw)
	addr := fs.String("addr", "127.0.0.1:8080", "address to listen on (local only by default: opening a PR runs your gh login and your LLM)")
	cache := fs.String("cache", "", "where clones and finished pages are kept (default ~/.diffora/serve)")
	// The default is auto, not the llm section of a config file: the repos served
	// here are other people's, so theirs is not read.
	backend := fs.String("backend", cmp.Or(os.Getenv("DIFFORA_BACKEND"), "auto"), "how to reach an LLM: auto, claude, api or openai")
	model := fs.String("model", os.Getenv("DIFFORA_MODEL"), "model for the api backend (default "+llm.DefaultModel+") or the openai backend (no default)")
	claudeBin := fs.String("claude-bin", "claude", "the claude command")
	noRoute := fs.Bool("no-route", false, "do not ask an LLM to write the review route")
	noTrace := fs.Bool("no-trace", false, "match files to stations only; do not follow changed lines to the lines they cross")
	logDir := fs.String("log-dir", "", "where the daily log files go (default <cache>/logs)")
	noLog := fs.Bool("no-log", false, "write the log to the terminal only, not to a file")
	private := fs.Bool("private", false, "also open PRs in private repositories your gh login can read (for your own machine only)")
	verbose := fs.Bool("v", false, "log the status polls and every line of build output too")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	dir := *cache
	if dir == "" {
		h, err := os.UserHomeDir()
		if err != nil {
			fmt.Fprintf(errw, "diffora: %v\n", err)
			return 2
		}
		dir = filepath.Join(h, ".diffora", "serve")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		fmt.Fprintf(errw, "diffora: %v\n", err)
		return 2
	}
	pass := []string{"-backend", *backend, "-claude-bin", *claudeBin}
	if *model != "" {
		pass = append(pass, "-model", *model)
	}
	if *noRoute {
		pass = append(pass, "-no-route")
	}
	if *noTrace {
		pass = append(pass, "-no-trace")
	}
	// One line per event, to the terminal and to a file per day.
	var sink io.Writer = errw
	logPath := ""
	if !*noLog {
		ld := *logDir
		if ld == "" {
			ld = filepath.Join(dir, "logs")
		}
		df, err := newDailyFile(ld, "serve")
		if err != nil {
			fmt.Fprintf(errw, "diffora: cannot open the log in %s: %v\n", ld, err)
			return 2
		}
		defer df.Close()
		sink = io.MultiWriter(errw, df)
		logPath = filepath.Join(ld, "serve-<date>.log")
	}
	level := slog.LevelInfo
	if *verbose {
		level = slog.LevelDebug
	}
	lg := slog.New(slog.NewTextHandler(sink, &slog.HandlerOptions{Level: level}))

	s := newServer(dir)
	s.log = lg
	s.check = githubCheck
	s.allowPrivate = *private
	s.build = serveBuild(view, dir, pass, s.repoLock, lg)
	b, err := ai.PickBackend(*backend, os.Getenv("ANTHROPIC_API_KEY"), *model, *claudeBin)
	s.logins = func() error { return signedIn(*private && !*noRoute, b, err, *claudeBin) }
	if err != nil {
		lg.Warn("the PR chat is off", "reason", err.Error())
	} else {
		lg.Info("chat", "backend", b.Name())
		s.ask = func(ctx context.Context, in ask.Input) (string, error) { return ask.Answer(ctx, b, in, nil) }
	}
	srv := &http.Server{Addr: *addr, Handler: s.handler(), ReadHeaderTimeout: 10 * time.Second}
	lg.Info("serving", "url", "http://"+*addr, "private", *private, "cache", dir, "log", logPath)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		fmt.Fprintf(errw, "diffora: %v\n", err)
		return 2
	}
	return 0
}

// dailyFile appends to <dir>/<prefix>-YYYY-MM-DD.log and starts a new file when
// the date changes. Old files are left alone; delete them when you like.
type dailyFile struct {
	mu     sync.Mutex
	dir    string
	prefix string
	day    string
	f      *os.File
}

func newDailyFile(dir, prefix string) (*dailyFile, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	d := &dailyFile{dir: dir, prefix: prefix}
	d.mu.Lock()
	defer d.mu.Unlock()
	if err := d.open(time.Now()); err != nil {
		return nil, err
	}
	return d, nil
}

func (d *dailyFile) open(now time.Time) error {
	if d.f != nil {
		d.f.Close()
	}
	day := now.Format("2006-01-02")
	// 0600: the log names repositories and pull requests people looked at.
	f, err := os.OpenFile(filepath.Join(d.dir, d.prefix+"-"+day+".log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		d.f = nil
		return err
	}
	d.f, d.day = f, day
	return nil
}

func (d *dailyFile) Write(p []byte) (int, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if now := time.Now(); d.f == nil || now.Format("2006-01-02") != d.day {
		if err := d.open(now); err != nil {
			return 0, err
		}
	}
	return d.f.Write(p)
}

func (d *dailyFile) Close() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.f == nil {
		return nil
	}
	return d.f.Close()
}
