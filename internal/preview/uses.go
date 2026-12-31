package preview

import (
	"strings"

	"github.com/phuzle/alm-preview/internal/state"
)

// Use is one consumer's use of a provider: the consumer named once, with
// every service it takes from it.
type Use struct {
	Consumer string
	Services []string
}

// String is "shop/checkout (pg, redis)".
func (u Use) String() string { return u.Consumer + " (" + strings.Join(u.Services, ", ") + ")" }

// Sentence is "shop/checkout uses pg and redis".
func (u Use) Sentence() string { return u.Consumer + " uses " + andList(u.Services) }

// GroupUses names each consumer once, in the order they first appear, with
// the provider's names for the services it takes. keep, when not nil, picks
// which attachments count.
func GroupUses(atts []state.Attachment, keep func(state.Attachment) bool) []Use {
	var out []Use
	at := map[string]int{}
	for _, a := range atts {
		if keep != nil && !keep(a) {
			continue
		}
		svc := a.ProviderService
		if svc == "" {
			svc = a.Service
		}
		i, ok := at[a.Consumer]
		if !ok {
			i = len(out)
			at[a.Consumer] = i
			out = append(out, Use{Consumer: a.Consumer})
		}
		if !contains(out[i].Services, svc) {
			out[i].Services = append(out[i].Services, svc)
		}
	}
	return out
}

// UsedBy is a provider's "used by" lines, one per consumer.
func UsedBy(atts []state.Attachment) []string {
	var out []string
	for _, u := range GroupUses(atts, nil) {
		out = append(out, u.String())
	}
	return out
}

// andList is "a", "a and b", "a, b and c".
func andList(xs []string) string {
	switch len(xs) {
	case 0:
		return ""
	case 1:
		return xs[0]
	}
	return strings.Join(xs[:len(xs)-1], ", ") + " and " + xs[len(xs)-1]
}

// uniq keeps the first of each, in order.
func uniq(xs []string) []string {
	var out []string
	for _, x := range xs {
		if !contains(out, x) {
			out = append(out, x)
		}
	}
	return out
}
