package memsync

// Carrying memory to a rented computer. It is not on the network and gets no
// pass: this computer brings it the notes of one project, sealed so that only
// that computer can open them, and afterwards fetches what the agent learned.

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Shell runs a script on the rented computer and returns what it printed.
type Shell func(script string) (string, error)

const (
	maxCarried = 50 << 20
	chunk      = 90_000 // one shell argument holds 128 KB at most
)

// Text that looks like a key or a password. A note with one in it stays home.
var secrets = []*regexp.Regexp{
	regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY`),
	regexp.MustCompile(`\b(sk|pk|rk|ck|pp|whsec|polar|glpat|npm|hf|gsk|xai)[-_][A-Za-z0-9_-]{20,}`),
	regexp.MustCompile(`\b(gh[pousr]_|github_pat_|xox[abprs]-|AKIA|ASIA|AIza|GOCSPX-|EAA)[A-Za-z0-9_-]{14,}`),
	regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\.`),
	regexp.MustCompile(`://[^/\s:@]+:[^/\s:@]{6,}@`),
	regexp.MustCompile(`(?i)(password|passwd|passphrase|secret|token|api[ _-]?key)["'` + "`" + `*]*\s*(is|[:=])\s*["'` + "`" + `]?[^\s"'` + "`" + `]*[0-9][^\s"'` + "`" + `]*`),
}

func hasSecret(b []byte) bool {
	return slices.ContainsFunc(secrets, func(r *regexp.Regexp) bool { return r.Match(b) })
}

// Carried is what a rented computer was given.
type Carried struct {
	Files int
	Held  []string // notes that stayed home: a key or a password seems to be in them
	s     *Store
	base  *Base
	sh    Shell
	key   []byte
}

// boxHead: where the agent on that computer looks for the notes of the folder it works in.
const boxHead = `set -eu; umask 077
w=$HOME/.cerver/carry
d=$HOME/.claude/projects/$(pwd -P | tr -d '\n' | LC_ALL=C sed 's/[^A-Za-z0-9]/-/g')/memory
`

// Carry puts the notes of one project on a rented computer.
func Carry(s *Store, sh Shell) (*Carried, error) {
	if s.Share == Skills {
		return nil, errors.New("only the notes of a project can go to a rented computer")
	}
	files, base, held, err := pack(s)
	if err != nil {
		return nil, err
	}
	if len(base.Files) == 0 {
		return nil, fmt.Errorf("%s: no notes to carry on this computer", Say(s.Share))
	}
	out, err := sh(boxHead + `rm -rf "$w"; mkdir -p "$w"
openssl genpkey -quiet -algorithm RSA -pkeyopt rsa_keygen_bits:3072 -out "$w/own" 2>/dev/null || openssl genpkey -algorithm RSA -pkeyopt rsa_keygen_bits:3072 -out "$w/own" 2>/dev/null
openssl pkey -in "$w/own" -pubout`)
	if err != nil {
		return nil, fmt.Errorf("prepare the computer: %w", err)
	}
	pub, err := publicKey(out)
	if err != nil {
		return nil, err
	}
	c := &Carried{Files: len(base.Files), Held: held, s: s, base: base, sh: sh, key: make([]byte, 64)}
	if _, err := rand.Read(c.key); err != nil {
		return nil, err
	}
	// Hex, so the shell there can use it as it is.
	locked, err := rsa.EncryptOAEP(sha256.New(), rand.Reader, pub, []byte(hex.EncodeToString(c.key)), nil)
	if err != nil {
		return nil, err
	}
	sealed, err := seal(c.key, files)
	if err != nil {
		return nil, err
	}
	text := base64.StdEncoding.EncodeToString(sealed)
	for i := 0; i < len(text); i += chunk {
		if _, err := sh(boxHead + `printf %s '` + text[i:min(i+chunk, len(text))] + `' >> "$w/in64"`); err != nil {
			return nil, fmt.Errorf("bring the notes: %w", err)
		}
	}
	_, err = sh(boxHead + `cd "$w"
printf %s '` + base64.StdEncoding.EncodeToString(locked) + `' | openssl base64 -d -A > k
openssl pkeyutl -decrypt -inkey own -pkeyopt rsa_padding_mode:oaep -pkeyopt rsa_oaep_md:sha256 -in k -out key
openssl base64 -d -A -in in64 -out in
` + boxKeys + `
head -c 32 in > mac; tail -c +33 in > body
openssl dgst -sha256 -mac HMAC -macopt hexkey:"$m" -binary body | cmp -s - mac || { echo "the notes were changed on the way" >&2; exit 1; }
tail -c +17 body | openssl enc -d -aes-256-ctr -K "$e" -iv "$(head -c 16 body | od -An -v -tx1 | tr -d ' \n')" -out notes.tgz
rm -rf "$d"; mkdir -p "$d"; tar -xzf notes.tgz -C "$d"
rm -f own k in in64 mac body notes.tgz`)
	if err != nil {
		return nil, fmt.Errorf("open the notes there: %w", err)
	}
	return c, nil
}

const boxKeys = `e=$(head -c 64 key); m=$(tail -c 64 key)`

// Fetch brings home what changed there. Notes that are gone there stay here:
// a rented computer may add and correct, never remove.
func (c *Carried) Fetch() (Result, error) {
	out, err := c.sh(boxHead + `cd "$w"; ` + boxKeys + `
mkdir -p "$d"; tar -czf out.tgz -C "$d" .
openssl rand -out body 16
openssl enc -aes-256-ctr -K "$e" -iv "$(od -An -v -tx1 body | tr -d ' \n')" -in out.tgz -out ct
cat ct >> body
{ openssl dgst -sha256 -mac HMAC -macopt hexkey:"$m" -binary body; cat body; } | openssl base64 -A > out64
rm -f out.tgz ct body; wc -c < out64`)
	if err != nil {
		return Result{}, fmt.Errorf("fetch the notes: %w", err)
	}
	var size int
	if _, err := fmt.Sscan(out, &size); err != nil || size > maxCarried {
		return Result{}, fmt.Errorf("fetch the notes: unexpected size %q", strings.TrimSpace(out))
	}
	var text strings.Builder
	for i := 0; i < size; i += chunk {
		part, err := c.sh(boxHead + fmt.Sprintf(`tail -c +%d "$w/out64" | head -c %d`, i+1, chunk))
		if err != nil {
			return Result{}, fmt.Errorf("fetch the notes: %w", err)
		}
		text.WriteString(strings.TrimSpace(part))
	}
	sealed, err := base64.StdEncoding.DecodeString(text.String())
	if err != nil {
		return Result{}, fmt.Errorf("fetch the notes: %w", err)
	}
	plain, err := open(c.key, sealed)
	if err != nil {
		return Result{}, err
	}
	there, err := unpack(plain)
	if err != nil {
		return Result{}, err
	}
	for p := range c.base.Files {
		if _, ok := there[p]; !ok {
			delete(c.base.Files, p)
		}
	}
	r, err := Sync(c.s, there, c.base)
	if err != nil {
		return r, err
	}
	// Nothing goes back to that computer while it works, so the next round
	// starts from what it had now, not from what this computer has.
	next := &Base{Files: map[string]string{}, Index: string(there[Index].text)}
	for p, f := range there {
		next.Files[p] = Sum(f.text)
	}
	c.base = next
	return r, nil
}

// Wipe takes the notes and the key off that computer.
func (c *Carried) Wipe() error {
	_, err := c.sh(boxHead + `rm -rf "$d" "$w"`)
	return err
}

func pack(s *Store) ([]byte, *Base, []string, error) {
	m, err := s.Manifest()
	if err != nil {
		return nil, nil, nil, err
	}
	base := &Base{Files: map[string]string{}}
	var buf bytes.Buffer
	z := gzip.NewWriter(&buf)
	t := tar.NewWriter(z)
	total := 0
	var held []string
	for _, p := range sorted(m.Files) {
		b, err := s.Read(p)
		if err != nil {
			return nil, nil, nil, err
		}
		if hasSecret(b) {
			held = append(held, p)
			continue
		}
		if total += len(b); total > maxCarried {
			return nil, nil, nil, errors.New("these notes are too big to carry (over 50 MB)")
		}
		if err := t.WriteHeader(&tar.Header{Name: p, Typeflag: tar.TypeReg, Mode: 0o600, Size: int64(len(b)), ModTime: time.Unix(m.Files[p].Time, 0)}); err != nil {
			return nil, nil, nil, err
		}
		if _, err := t.Write(b); err != nil {
			return nil, nil, nil, err
		}
		base.Files[p] = Sum(b)
		if p == Index {
			base.Index = string(b)
		}
	}
	if err := errors.Join(t.Close(), z.Close()); err != nil {
		return nil, nil, nil, err
	}
	return buf.Bytes(), base, held, nil
}

// box is what came back, kept in memory: nothing from a rented computer is
// written to disk before the store has checked its name.
type box map[string]boxFile
type boxFile struct {
	text []byte
	time int64
}

func unpack(b []byte) (box, error) {
	z, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	out := box{}
	left := int64(maxCarried)
	for t := tar.NewReader(z); ; {
		h, err := t.Next()
		if err == io.EOF {
			return out, nil
		}
		if err != nil {
			return nil, err
		}
		name := strings.TrimPrefix(h.Name, "./")
		if left -= h.Size; left < 0 {
			return nil, errors.New("too much came back from that computer (over 50 MB)")
		}
		if h.Typeflag != tar.TypeReg || h.Size > MaxFile || !carried(name) {
			continue
		}
		text, err := io.ReadAll(t)
		if err != nil {
			return nil, err
		}
		out[name] = boxFile{text, h.ModTime.Unix()}
	}
}

func (x box) Manifest(string) (Manifest, error) {
	m := Manifest{Files: map[string]File{}}
	for p, f := range x {
		m.Files[p] = File{Sha: Sum(f.text), Time: f.time}
	}
	return m, nil
}
func (x box) Read(_, rel string) ([]byte, error)               { return x[rel].text, nil }
func (x box) Write(string, string, []byte, File, string) error { return nil } // it is about to be gone
func (x box) Delete(string, string, string) error              { return nil }
func (x box) Link(string, string, string) error                { return nil }

func publicKey(out string) (*rsa.PublicKey, error) {
	p, _ := pem.Decode([]byte(out))
	if p == nil {
		return nil, errors.New("that computer gave no key to seal the notes with")
	}
	k, err := x509.ParsePKIXPublicKey(p.Bytes)
	if err != nil {
		return nil, err
	}
	pub, ok := k.(*rsa.PublicKey)
	if !ok || pub.N.BitLen() < 3072 {
		return nil, errors.New("that computer gave a weak key")
	}
	return pub, nil
}

// Sealed: HMAC-SHA256 (32), IV (16), then AES-256-CTR. The key is one half for each.
func seal(key, plain []byte) ([]byte, error) {
	body := make([]byte, 16+len(plain))
	if _, err := rand.Read(body[:16]); err != nil {
		return nil, err
	}
	b, err := aes.NewCipher(key[:32])
	if err != nil {
		return nil, err
	}
	cipher.NewCTR(b, body[:16]).XORKeyStream(body[16:], plain)
	h := hmac.New(sha256.New, key[32:])
	h.Write(body)
	return append(h.Sum(nil), body...), nil
}

func open(key, sealed []byte) ([]byte, error) {
	if len(sealed) < 48 {
		return nil, errors.New("the notes came back incomplete")
	}
	h := hmac.New(sha256.New, key[32:])
	h.Write(sealed[32:])
	if !hmac.Equal(h.Sum(nil), sealed[:32]) {
		return nil, errors.New("the notes were changed on the way back")
	}
	b, err := aes.NewCipher(key[:32])
	if err != nil {
		return nil, err
	}
	plain := make([]byte, len(sealed)-48)
	cipher.NewCTR(b, sealed[32:48]).XORKeyStream(plain, sealed[48:])
	return plain, nil
}
