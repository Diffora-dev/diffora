package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"github.com/Diffora-dev/diffora/internal/gitaccess/prurl"
	"github.com/Diffora-dev/diffora/web/page"
)

// localEdit serves the page `diffora view -edit` built, on this machine only,
// so the author can change the map from the page: give unowned files to a
// station, rename stations, move them between zones, edit the review. Every
// save goes into the local clone's files (the station file, the review file);
// nothing is committed or pushed. If git does not track the station file, the
// change simply stays local. After a save the page is built again from the
// files and the browser reloads it.
type localEdit struct {
	dir, file, head string
	page            string
	ref             prurl.Ref
	rebuild         func() error

	mu   sync.Mutex
	undo []string // the station file before each save, newest last
}

func (l *localEdit) handler() http.Handler {
	return localOnly(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		switch {
		case r.Method == http.MethodPost && strings.HasPrefix(p, "/api/edit/"):
			l.edit(w, r)
		case strings.HasPrefix(p, commentsPath):
			handleComments(w, r, func(ref prurl.Ref) bool {
				return ref.Owner == l.ref.Owner && ref.Repo == l.ref.Repo && ref.Number == l.ref.Number
			})
		case r.Method != http.MethodGet && r.Method != http.MethodHead:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		case p == page.CapabilitiesPath:
			// no /api/file or /api/graph here: the page has what it embeds
			page.ServeCapabilities(w, page.Capabilities{Edit: true, Assign: true, Undo: true, Comments: true})
		case p == "/":
			http.Redirect(w, r, l.ref.Path(), http.StatusFound)
		case p == l.ref.Path():
			w.Header().Set("Cache-Control", "no-store")
			http.ServeFile(w, r, l.page)
		default:
			http.NotFound(w, r)
		}
	}))
}

// edit takes POST /api/edit/<stations|review|undo>/<owner>/<repo>/<number>[?dry=1].
func (l *localEdit) edit(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/api/edit/"), "/")
	if len(parts) != 4 || !sameOrigin(r) || parts[1] != l.ref.Owner || parts[2] != l.ref.Repo || parts[3] != fmt.Sprint(l.ref.Number) {
		http.Error(w, "bad edit address", http.StatusBadRequest)
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	body := http.MaxBytesReader(w, r.Body, 1<<20)
	reply := editReply{OK: true}
	var err error
	switch parts[0] {
	case "stations":
		dry := r.URL.Query().Get("dry") == "1"
		reply.stationSave, err = editStationFile(l.dir, l.head, l.file, body, dry)
		if err == nil && !dry {
			l.undo = append(l.undo, reply.old)
			if err = l.rebuild(); err != nil {
				// the page could not be built from the new file: put the old one back
				l.undo = l.undo[:len(l.undo)-1]
				_ = writeAtomic(filepath.Join(l.dir, l.file), reply.old)
				_ = l.rebuild()
				err = fmt.Errorf("the page could not be built from the changed station file, so the change was taken back: %v", err)
			}
		}
		reply.Undo = len(l.undo) > 0
	case "undo":
		if len(l.undo) == 0 {
			err = errors.New("there is nothing to undo")
			break
		}
		prev := l.undo[len(l.undo)-1]
		if err = writeAtomic(filepath.Join(l.dir, l.file), prev); err == nil {
			l.undo = l.undo[:len(l.undo)-1]
			err = l.rebuild()
		}
		reply.File, reply.Tracked, reply.Undo = filepath.ToSlash(l.file), tracked(l.dir, l.file), len(l.undo) > 0
	case "review":
		rep, perr := pageReport(l.page)
		if perr != nil {
			err = perr
			break
		}
		if reply.File, err = saveReviewIn(l.dir, l.ref.Number, rep, body); err == nil {
			err = l.rebuild()
		}
	default:
		http.Error(w, "unknown edit", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if err != nil {
		w.WriteHeader(http.StatusUnprocessableEntity)
		json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}
	json.NewEncoder(w).Encode(reply)
}

// ServeLocalEdit serves the built page at page for `diffora view -edit` and opens it.
// Saves go to file in the clone at dir; rebuild builds the page again after each save.
func ServeLocalEdit(dir, file, head, page string, ref prurl.Ref, rebuild func() error, open bool, errw io.Writer) int {
	return serveLocal(&localEdit{dir: dir, file: file, head: head, page: page, ref: ref, rebuild: rebuild}, open, errw)
}

var openURL, serve = OpenFile, http.Serve

// serveLocal listens on a free port of 127.0.0.1, says where, opens the page if
// asked, and serves until the process is stopped.
func serveLocal(l *localEdit, open bool, errw io.Writer) int {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		fmt.Fprintf(errw, "diffora: cannot start the editing server: %v\n", err)
		return 2
	}
	url := "http://" + ln.Addr().String() + l.ref.Path()
	where := "not tracked by git, so changes stay on this machine"
	if tracked(l.dir, l.file) {
		where = "tracked by git; changes are left in your working tree for you to commit"
	}
	fmt.Fprintf(errw, "diffora: the page is editable at %s\ndiffora: saves go to %s (%s). Press Ctrl-C to stop\n", url, l.file, where)
	if open {
		if err := openURL(url); err != nil {
			fmt.Fprintf(errw, "diffora: could not open the page: %v (open %s yourself)\n", err, url)
		}
	}
	if err := serve(ln, l.handler()); err != nil && !errors.Is(err, http.ErrServerClosed) {
		fmt.Fprintf(errw, "diffora: %v\n", err)
		return 2
	}
	return 0
}

// OpenFile opens path with the system's default app.
func OpenFile(path string) error {
	switch runtime.GOOS {
	case "darwin":
		return exec.Command("open", path).Start()
	case "windows":
		return exec.Command("cmd", "/c", "start", "", path).Start()
	default:
		return exec.Command("xdg-open", path).Start()
	}
}
