package desktop

import "slices"

// ForgetHandle detaches a person as an owner or helper without deleting a
// physical device that other people may still use.
func (r *Registry) ForgetHandle(handle string) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.reload(); err != nil {
		return 0, err
	}
	n := 0
	for i := range r.devices {
		d := &r.devices[i]
		if d.Owner == handle {
			d.Owner = ""
			d.Repos = nil
			n++
		}
		before := len(d.Helpers)
		d.Helpers = slices.DeleteFunc(d.Helpers, func(h string) bool { return h == handle })
		n += before - len(d.Helpers)
	}
	if n == 0 {
		return 0, nil
	}
	return n, r.save()
}
