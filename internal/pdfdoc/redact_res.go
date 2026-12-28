package pdfdoc

import (
	"fmt"

	"github.com/IvanDec0/go-pdfgen/internal/pdfcore"
)

// resourceState provides copy-on-write access to a content stream's resource
// dictionary. Read lookups use the original resources; any mutation clones the
// top-level dictionary and the affected subdictionary so shared resources are
// never modified in place.
type resourceState struct {
	doc  *Document
	base pdfcore.Dict
	own  pdfcore.Dict
}

func newResourceState(doc *Document, base pdfcore.Dict) *resourceState {
	return &resourceState{doc: doc, base: base}
}

func (r *resourceState) current() pdfcore.Dict {
	if r.own != nil {
		return r.own
	}
	return r.base
}

func (r *resourceState) owns() bool { return r.own != nil }

func (r *resourceState) ensureOwn() pdfcore.Dict {
	if r.own == nil {
		if r.base != nil {
			r.own = r.base.Clone()
		} else {
			r.own = make(pdfcore.Dict)
		}
	}
	return r.own
}

func (r *resourceState) resolveDictObject(obj pdfcore.Object) (pdfcore.Dict, bool) {
	if r == nil || r.doc == nil || obj == nil {
		return nil, false
	}
	resolved, err := r.doc.file.Resolve(obj)
	if err != nil {
		return nil, false
	}
	dict, ok := resolved.(pdfcore.Dict)
	return dict, ok
}

// subdict returns a resolved resource subdictionary without cloning it.
func (r *resourceState) subdict(category string) (pdfcore.Dict, bool) {
	cur := r.current()
	if cur == nil {
		return nil, false
	}
	obj, ok := cur.Get(category)
	if !ok {
		return nil, false
	}
	return r.resolveDictObject(obj)
}

func (r *resourceState) lookupEntry(category, name string) (pdfcore.Object, bool) {
	dict, ok := r.subdict(category)
	if !ok {
		return nil, false
	}
	entry, ok := dict.Get(name)
	return entry, ok
}

func (r *resourceState) mutableSubdict(category string) (pdfcore.Dict, error) {
	own := r.ensureOwn()
	existing, ok := own.Get(category)
	if !ok {
		sub := make(pdfcore.Dict)
		own[category] = sub
		return sub, nil
	}
	resolved, err := r.doc.file.Resolve(existing)
	if err != nil {
		return nil, err
	}
	if dict, ok := resolved.(pdfcore.Dict); ok {
		cloned := dict.Clone()
		own[category] = cloned
		return cloned, nil
	}
	sub := make(pdfcore.Dict)
	own[category] = sub
	return sub, nil
}

func (r *resourceState) uniqueName(dict pdfcore.Dict, prefix string) string {
	for i := 1; ; i++ {
		name := fmt.Sprintf("%s%d", prefix, i)
		if _, exists := dict[name]; !exists {
			return name
		}
	}
}

// addXObject registers ref under a fresh resource name and returns the name.
func (r *resourceState) addXObject(ref pdfcore.Ref, prefix string) (string, error) {
	if prefix == "" {
		prefix = "RedactX"
	}
	sub, err := r.mutableSubdict("XObject")
	if err != nil {
		return "", err
	}
	name := r.uniqueName(sub, prefix)
	sub[name] = ref
	return name, nil
}

// removeXObjectIfUnused removes name from this resource dictionary when the
// caller reports that no remaining content operator references it.
func (r *resourceState) removeXObjectIfUnused(name string, used map[string]bool) error {
	if used[name] {
		return nil
	}
	sub, ok := r.subdict("XObject")
	if !ok {
		return nil
	}
	if _, exists := sub.Get(name); !exists {
		return nil
	}
	mut, err := r.mutableSubdict("XObject")
	if err != nil {
		return err
	}
	delete(mut, name)
	if len(mut) == 0 {
		delete(r.ensureOwn(), "XObject")
	}
	return nil
}

// pruneUnusedXObjects removes XObject resource entries that no longer have a
// corresponding Do operator in the rewritten content stream.
func (r *resourceState) pruneUnusedXObjects(used map[string]bool) error {
	sub, ok := r.subdict("XObject")
	if !ok {
		return nil
	}
	unused := false
	for name := range sub {
		if !used[name] {
			unused = true
			break
		}
	}
	if !unused {
		return nil
	}
	mut, err := r.mutableSubdict("XObject")
	if err != nil {
		return err
	}
	for name := range mut {
		if !used[name] {
			delete(mut, name)
		}
	}
	if len(mut) == 0 {
		delete(r.ensureOwn(), "XObject")
	}
	return nil
}
