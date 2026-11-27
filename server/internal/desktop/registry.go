package desktop

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"github.com/rauan/ziz/internal/crypt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// Device is a computer Ziz may operate: a parent's laptop, a colleague's PC.
type Device struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`            // «Мама», «Бухгалтерия-2»
	TokenHash string    `json:"token_hash"`      // sha256 of the device token
	Owner     string    `json:"owner,omitempty"` // the chat handle of the person who uses this computer («связать»)
	Helpers   []string  `json:"helpers"`         // chat handles that help this computer's person («помогать»)
	OS        string    `json:"os,omitempty"`
	Added     time.Time `json:"added"`
	// Repos is the whitelist of folders a coding agent (задача 28) may run
	// in on this computer — only the device's Owner sets it, never a helper.
	Repos []string `json:"repos,omitempty"`
}

// Linked reports whether the computer belongs to someone who also talks to
// Ziz in a chat — then requests from it get the whole Ziz, not just the computer.
func (d Device) Linked() bool { return d.Owner != "" }

// Registry keeps devices in data/devices.json. `ziz device add` writes it,
// the running server re-reads it when it changes.
type Registry struct {
	path    string
	key     []byte
	dir     string
	mu      sync.Mutex
	devices []Device
	mod     time.Time
}

func OpenRegistry(dir string, key []byte) (*Registry, error) {
	if err := crypt.RequireKey(key, "devices.json"); err != nil {
		return nil, err
	}
	r := &Registry{path: filepath.Join(dir, "devices.json"), key: key, dir: dir}
	return r, r.reload()
}

func (r *Registry) reload() error {
	st, err := os.Stat(r.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if st.ModTime().Equal(r.mod) {
		return nil
	}
	var ds []Device
	if _, err := crypt.LoadOrMigrateJSON(r.path, r.key, "desktop/registry", crypt.PreEncryptBackupDir(r.dir, time.Now()), &ds); err != nil {
		return fmt.Errorf("devices.json: %w", err)
	}
	st, err = os.Stat(r.path)
	if err != nil {
		return err
	}
	r.devices, r.mod = ds, st.ModTime()
	return nil
}

func (r *Registry) save() error {
	if err := os.MkdirAll(filepath.Dir(r.path), 0700); err != nil {
		return err
	}
	if err := crypt.SaveJSON(r.path, r.key, "desktop/registry", r.devices); err != nil {
		return err
	}
	if st, err := os.Stat(r.path); err == nil {
		r.mod = st.ModTime()
	}
	return nil
}

func hashToken(t string) string {
	h := sha256.Sum256([]byte(t))
	return hex.EncodeToString(h[:])
}

// Add registers a device and returns its token (shown once).
func (r *Registry) Add(name string, helpers []string) (Device, string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return Device{}, "", errors.New("нужно имя компьютера")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.reload(); err != nil {
		return Device{}, "", err
	}
	if r.find(name) != nil {
		return Device{}, "", fmt.Errorf("компьютер «%s» уже есть", name)
	}
	tok := make([]byte, 24)
	_, _ = rand.Read(tok)
	token := hex.EncodeToString(tok)
	id := make([]byte, 3)
	_, _ = rand.Read(id)
	d := Device{ID: "d" + hex.EncodeToString(id), Name: name, TokenHash: hashToken(token), Helpers: helpers, Added: time.Now()}
	r.devices = append(r.devices, d)
	return d, token, r.save()
}

// Register is self-service: a freshly installed app gets its own token.
func (r *Registry) Register(name, os string) (Device, string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		name = "Компьютер"
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.reload(); err != nil {
		return Device{}, "", err
	}
	base, n := name, 2
	for r.find(name) != nil { // two «MacBook Pro» → «MacBook Pro 2»
		name = fmt.Sprintf("%s %d", base, n)
		n++
	}
	tok := make([]byte, 24)
	_, _ = rand.Read(tok)
	token := hex.EncodeToString(tok)
	id := make([]byte, 3)
	_, _ = rand.Read(id)
	d := Device{ID: "d" + hex.EncodeToString(id), Name: name, TokenHash: hashToken(token), OS: os, Added: time.Now()}
	r.devices = append(r.devices, d)
	return d, token, r.save()
}

// Link makes handle the computer's owner (asOwner) or one of its helpers.
func (r *Registry) Link(id, handle string, asOwner bool) (Device, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.reload(); err != nil {
		return Device{}, err
	}
	d := r.find(id)
	if d == nil {
		return Device{}, errors.New("компьютер не найден")
	}
	if asOwner {
		d.Owner = handle
		d.Helpers = slices.DeleteFunc(d.Helpers, func(h string) bool { return h == handle })
	} else if handle != d.Owner {
		d.Helpers = mergeHandles(d.Helpers, []string{handle})
	}
	return *d, r.save()
}

// Unlink forgets the owner and helpers: the computer is standalone again.
func (r *Registry) Unlink(id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.reload(); err != nil {
		return err
	}
	d := r.find(id)
	if d == nil {
		return errors.New("компьютер не найден")
	}
	d.Owner, d.Helpers = "", nil
	return r.save()
}

// Ensure adds or updates a device with a known token (the legacy single
// ZIZ_DESKTOP_TOKEN from .env).
func (r *Registry) Ensure(name, token string, helpers []string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.reload(); err != nil {
		return err
	}
	h := hashToken(token)
	for i, d := range r.devices {
		if d.TokenHash == h {
			r.devices[i].Helpers = mergeHandles(d.Helpers, helpers)
			return r.save()
		}
	}
	id := make([]byte, 3)
	_, _ = rand.Read(id)
	r.devices = append(r.devices, Device{ID: "d" + hex.EncodeToString(id), Name: name, TokenHash: h, Helpers: helpers, Added: time.Now()})
	return r.save()
}

func (r *Registry) Remove(name string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.reload(); err != nil {
		return err
	}
	d := r.find(name)
	if d == nil {
		return fmt.Errorf("компьютера «%s» нет", name)
	}
	id := d.ID
	r.devices = slices.DeleteFunc(r.devices, func(x Device) bool { return x.ID == id })
	return r.save()
}

// AllowRepo lets the device's owner add a folder to its code-agent
// whitelist (задача 28); anyone else, including helpers, is refused.
func (r *Registry) AllowRepo(ownerHandle, id, dir string) (Device, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.reload(); err != nil {
		return Device{}, err
	}
	d := r.find(id)
	if d == nil {
		return Device{}, errors.New("компьютер не найден")
	}
	if d.Owner != ownerHandle {
		return Device{}, errors.New("папки на компьютере может разрешать только его владелец")
	}
	if !slices.Contains(d.Repos, dir) {
		d.Repos = append(d.Repos, dir)
	}
	return *d, r.save()
}

// RepoAllowed reports whether dir is in d's code-agent whitelist.
func (d Device) RepoAllowed(dir string) bool { return slices.Contains(d.Repos, dir) }

// AddHelper lets another chat handle use a device.
func (r *Registry) AddHelper(name, handle string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.reload(); err != nil {
		return err
	}
	d := r.find(name)
	if d == nil {
		return fmt.Errorf("компьютера «%s» нет", name)
	}
	d.Helpers = mergeHandles(d.Helpers, []string{handle})
	return r.save()
}

func (r *Registry) List() []Device {
	r.mu.Lock()
	defer r.mu.Unlock()
	_ = r.reload()
	return slices.Clone(r.devices)
}

// ByToken authenticates a device.
func (r *Registry) ByToken(token string) (Device, bool) {
	if token == "" {
		return Device{}, false
	}
	h := hashToken(token)
	r.mu.Lock()
	defer r.mu.Unlock()
	_ = r.reload()
	for _, d := range r.devices {
		if subtle.ConstantTimeCompare([]byte(d.TokenHash), []byte(h)) == 1 {
			return d, true
		}
	}
	return Device{}, false
}

// For lists the devices a chat handle may operate (its own and those it helps with).
func (r *Registry) For(handle string) []Device {
	var out []Device
	for _, d := range r.List() {
		if d.Owner == handle || slices.Contains(d.Helpers, handle) {
			out = append(out, d)
		}
	}
	return out
}

func (r *Registry) find(name string) *Device {
	for i := range r.devices {
		if strings.EqualFold(r.devices[i].Name, name) || r.devices[i].ID == name {
			return &r.devices[i]
		}
	}
	return nil
}

func mergeHandles(a, b []string) []string {
	out := slices.Clone(a)
	for _, h := range b {
		if h != "" && !slices.Contains(out, h) {
			out = append(out, h)
		}
	}
	return out
}
