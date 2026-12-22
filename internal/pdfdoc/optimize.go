package pdfdoc

import "github.com/IvanDec0/go-pdfgen/internal/pdfcore"

// Optimize removes objects that are no longer reachable from the document
// trailer and returns how many were removed.
func (d *Document) Optimize() (int, error) {
	if err := d.rebuildPageTree(); err != nil {
		return 0, err
	}
	file := d.file
	reachable := make(map[int]bool)
	queue := make([]pdfcore.Ref, 0)
	enqueue := func(obj pdfcore.Object) {
		if ref, ok := obj.(pdfcore.Ref); ok && ref.Num > 0 && !reachable[ref.Num] {
			reachable[ref.Num] = true
			queue = append(queue, ref)
		}
	}
	for _, key := range []string{"Root", "Info", "Encrypt"} {
		if obj, ok := file.Trailer().Get(key); ok {
			enqueue(obj)
		}
	}
	for len(queue) > 0 {
		ref := queue[0]
		queue = queue[1:]
		obj, err := file.GetObject(ref.Num)
		if err != nil {
			continue
		}
		var walk func(pdfcore.Object)
		walk = func(current pdfcore.Object) {
			switch value := current.(type) {
			case pdfcore.Ref:
				if value.Num > 0 && !reachable[value.Num] {
					reachable[value.Num] = true
					queue = append(queue, value)
				}
			case pdfcore.Array:
				for _, item := range value {
					walk(item)
				}
			case pdfcore.Dict:
				for _, item := range value {
					walk(item)
				}
			case *pdfcore.Stream:
				if value != nil {
					for _, item := range value.Dict {
						walk(item)
					}
				}
			}
		}
		walk(obj)
	}
	removed := 0
	for _, num := range file.ObjectNumbers() {
		if reachable[num] {
			continue
		}
		if file.HasObject(num) {
			file.DeleteObject(num)
			removed++
		}
	}
	if removed > 0 {
		d.dirty = true
	}
	return removed, nil
}

// Trim is an alias for Optimize.
func (d *Document) Trim() (int, error) { return d.Optimize() }
