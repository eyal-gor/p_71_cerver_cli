package memsync

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// Port the main computer answers on, only at its own address in the network.
const Port = "8798"

// A web page can make a browser call an address, but not with this header:
// the browser asks first, and we never say yes.
const mark = "X-Cerver-Memory"

// Handler gives the memory to the account's own computers. mine says whether a
// caller's Cerver sign-in belongs to this same account.
func Handler(addr string, store func(share string) (*Store, error), shares func() []string, share func(name string, on bool) error, mine func(token string) bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if r.Host != addr || r.Header.Get(mark) == "" || token == "" || !mine(token) {
			http.Error(w, "not one of this account's computers", http.StatusForbidden)
			return
		}
		q := r.URL.Query()
		name, rel, was := q.Get("share"), q.Get("path"), q.Get("was")
		say := func(v any) { w.Header().Set("Content-Type", "application/json"); json.NewEncoder(w).Encode(v) }
		stop := func(err error) {
			code := http.StatusBadRequest
			if errors.Is(err, ErrChanged) {
				code = http.StatusConflict
			} else if os.IsNotExist(err) {
				code = http.StatusNotFound
			}
			http.Error(w, err.Error(), code)
		}
		if r.URL.Path == "/shares" {
			if r.Method == "POST" {
				if err := share(name, q.Get("on") != "no"); err != nil {
					stop(err)
					return
				}
			}
			say(shares())
			return
		}
		shared := false
		for _, s := range shares() {
			shared = shared || s == name
		}
		if !shared {
			http.Error(w, "not shared", http.StatusNotFound)
			return
		}
		s, err := store(name)
		if err != nil {
			stop(err)
			return
		}
		switch r.Method + " " + r.URL.Path {
		case "GET /manifest":
			m, err := s.Manifest()
			if err != nil {
				stop(err)
				return
			}
			say(m)
		case "GET /file":
			b, err := s.Read(rel)
			if err != nil {
				stop(err)
				return
			}
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Write(b)
		case "PUT /file":
			b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, MaxFile+1))
			if err == nil && Sum(b) != q.Get("sha") {
				err = fmt.Errorf("%s did not arrive whole", rel)
			}
			if err == nil {
				at, _ := strconv.ParseInt(q.Get("time"), 10, 64)
				err = s.Write(rel, b, File{Time: at, Exec: q.Get("exec") == "yes"}, was)
			}
			if err != nil {
				stop(err)
			}
		case "DELETE /file":
			if err := s.Delete(rel, was); err != nil {
				stop(err)
			}
		case "POST /link":
			s.Link(rel, q.Get("to"))
		default:
			http.NotFound(w, r)
		}
	})
}

// Remote is the main computer's memory, over the private network.
type Remote struct {
	Addr, Token string
	Client      *http.Client
}

func NewRemote(ip, token string) *Remote {
	return &Remote{Addr: ip + ":" + Port, Token: token, Client: &http.Client{
		Timeout:       30 * time.Second,
		Transport:     &http.Transport{Proxy: nil, IdleConnTimeout: time.Minute},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }, // never take the sign-in elsewhere
	}}
}

func (h *Remote) do(method, path string, q url.Values, body []byte) ([]byte, error) {
	req, err := http.NewRequest(method, "http://"+h.Addr+path+"?"+q.Encode(), bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set(mark, "1")
	req.Header.Set("Authorization", "Bearer "+h.Token)
	res, err := h.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 16<<20))
	if err != nil {
		return nil, err
	}
	if res.StatusCode == http.StatusConflict {
		return nil, ErrChanged
	}
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("the main computer answered %d: %s", res.StatusCode, strings.TrimSpace(string(b)))
	}
	return b, nil
}

func (h *Remote) Shares() (out []string, err error) {
	b, err := h.do("GET", "/shares", nil, nil)
	if err == nil {
		err = json.Unmarshal(b, &out)
	}
	return
}
func (h *Remote) Share(name string, on bool) error {
	q := url.Values{"share": {name}}
	if !on {
		q.Set("on", "no")
	}
	_, err := h.do("POST", "/shares", q, nil)
	return err
}
func (h *Remote) Manifest(share string) (m Manifest, err error) {
	b, err := h.do("GET", "/manifest", url.Values{"share": {share}}, nil)
	if err == nil {
		err = json.Unmarshal(b, &m)
	}
	return
}
func (h *Remote) Read(share, rel string) ([]byte, error) {
	return h.do("GET", "/file", url.Values{"share": {share}, "path": {rel}}, nil)
}
func (h *Remote) Write(share, rel string, b []byte, f File, was string) error {
	q := url.Values{"share": {share}, "path": {rel}, "was": {was}, "sha": {Sum(b)}, "time": {strconv.FormatInt(f.Time, 10)}}
	if f.Exec {
		q.Set("exec", "yes")
	}
	_, err := h.do("PUT", "/file", q, b)
	return err
}
func (h *Remote) Delete(share, rel, was string) error {
	_, err := h.do("DELETE", "/file", url.Values{"share": {share}, "path": {rel}, "was": {was}}, nil)
	return err
}
func (h *Remote) Link(share, name, to string) error {
	_, err := h.do("POST", "/link", url.Values{"share": {share}, "path": {name}, "to": {to}}, nil)
	return err
}
