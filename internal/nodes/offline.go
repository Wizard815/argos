package nodes

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// Offline is the stronger of the two switches on the Nodes page. Switching a
// node off only stops the pool placing models on it: a model may still start
// with its own command, and that command may reach the same PC another way
// (remote-llama over SSH). Taking a target offline means nothing Argos starts
// may use its GPU, for a card that must not be used at all (a dead fan, say).
//
// A target is a whole node ("pc2"), one of its cards ("pc2:0") or a card of
// this machine ("0").

var validGPU = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// ValidTarget reports whether s can name something to take offline.
func ValidTarget(s string) bool {
	node, gpu, isCard := strings.Cut(s, ":")
	if isCard {
		return ValidName(node) && validGPU.MatchString(gpu)
	}
	return ValidName(s) || IsLocalCard(s)
}

// IsLocalCard reports whether a target is a card of this machine: a plain
// number, as HIP_VISIBLE_DEVICES takes it.
func IsLocalCard(s string) bool {
	return s != "" && strings.Trim(s, "0123456789") == ""
}

// maxNote bounds the reason kept with an offline target.
const maxNote = 200

func cleanNote(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > maxNote {
		s = string(r[:maxNote])
	}
	return s
}

// SetOffline takes a target offline, with an optional reason, or puts it back
// online. Saved with the picks, so it survives a restart. The change applies
// even when saving it fails; the error then says it will not survive one.
func (r *Registry) SetOffline(target string, offline bool, note string) error {
	if !ValidTarget(target) {
		return fmt.Errorf("%q does not name a node or a GPU", target)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if offline {
		r.offline[target] = cleanNote(note)
	} else {
		delete(r.offline, target)
	}
	return r.saveLocked()
}

// Offline is every target taken offline, with its reason.
func (r *Registry) Offline() map[string]string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make(map[string]string, len(r.offline))
	for k, v := range r.offline {
		out[k] = v
	}
	return out
}

// OfflineTargets is the names of the targets taken offline, sorted.
func (r *Registry) OfflineTargets() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]string, 0, len(r.offline))
	for k := range r.offline {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// CardOffline reports whether a card (by its pool id: "0", "pc2:0") is
// offline, itself or with its whole node.
func (r *Registry) CardOffline(id string) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.cardOfflineLocked(id)
}

func (r *Registry) cardOfflineLocked(id string) bool {
	if _, ok := r.offline[id]; ok {
		return true
	}
	if node, _ := SplitCard(id); node != "" {
		_, ok := r.offline[node]
		return ok
	}
	return false
}

// nodeOfflineLocked reports whether nothing on the node may be used: it is
// offline itself, or every one of its cards is.
func (r *Registry) nodeOfflineLocked(n *Node) bool {
	if _, ok := r.offline[n.Name]; ok {
		return true
	}
	if len(n.GPUs) == 0 {
		return false
	}
	for _, g := range n.GPUs {
		if !r.cardOfflineLocked(CardID(n.Name, g.ID)) {
			return false
		}
	}
	return true
}
