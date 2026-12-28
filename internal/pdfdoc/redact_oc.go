package pdfdoc

import (
	"fmt"

	"github.com/IvanDec0/go-pdfgen/internal/pdfcontent"
	"github.com/IvanDec0/go-pdfgen/internal/pdfcore"
)

type ocEvaluation int

const (
	ocNotOptional ocEvaluation = iota
	ocVisible
	ocHidden
	ocUnknown
)

type ocEvaluator struct {
	doc        *Document
	configured bool
	baseOn     bool
	baseKnown  bool
	onRefs     map[int]bool
	offRefs    map[int]bool
}

func newOCEvaluator(doc *Document) (*ocEvaluator, error) {
	ev := &ocEvaluator{
		doc:       doc,
		baseOn:    true,
		baseKnown: true,
		onRefs:    make(map[int]bool),
		offRefs:   make(map[int]bool),
	}
	obj, ok := doc.catalog.Get("OCProperties")
	if !ok || pdfcore.IsNull(obj) {
		return ev, nil
	}
	ev.configured = true
	resolved, err := doc.file.Resolve(obj)
	if err != nil {
		return nil, fmt.Errorf("%w: optional content properties: %v", ErrRedactOptionalContent, err)
	}
	props, ok := resolved.(pdfcore.Dict)
	if !ok {
		return nil, fmt.Errorf("%w: OCProperties is not a dictionary", ErrRedactOptionalContent)
	}
	dObj, ok := props.Get("D")
	if !ok || pdfcore.IsNull(dObj) {
		return ev, nil
	}
	resolvedD, err := doc.file.Resolve(dObj)
	if err != nil {
		return nil, fmt.Errorf("%w: optional content default configuration: %v", ErrRedactOptionalContent, err)
	}
	config, ok := resolvedD.(pdfcore.Dict)
	if !ok {
		return nil, fmt.Errorf("%w: OCProperties D is not a dictionary", ErrRedactOptionalContent)
	}
	if baseObj, ok := config.Get("BaseState"); ok {
		resolvedBase, err := doc.file.Resolve(baseObj)
		if err != nil {
			ev.baseKnown = false
			return ev, nil
		}
		switch name, _ := resolvedBase.(pdfcore.Name); string(name) {
		case "ON", "":
			ev.baseOn = true
		case "OFF":
			ev.baseOn = false
		default:
			ev.baseKnown = false
		}
	}
	loadRefSet := func(key string, target map[int]bool) {
		arrObj, ok := config.Get(key)
		if !ok || pdfcore.IsNull(arrObj) {
			return
		}
		resolvedArr, err := doc.file.Resolve(arrObj)
		if err != nil {
			return
		}
		arr, ok := resolvedArr.(pdfcore.Array)
		if !ok {
			return
		}
		for _, item := range arr {
			if ref, ok := item.(pdfcore.Ref); ok && ref.Num > 0 {
				target[ref.Num] = true
			} else if item != nil {
				// Direct optional-content dictionaries in ON/OFF cannot be
				// matched by reference; mark configuration ambiguous.
				ev.baseKnown = false
			}
		}
	}
	loadRefSet("ON", ev.onRefs)
	loadRefSet("OFF", ev.offRefs)
	return ev, nil
}

func (ev *ocEvaluator) evaluateOC(obj pdfcore.Object, res *resourceState, depth int, seen map[int]bool) ocEvaluation {
	if obj == nil || pdfcore.IsNull(obj) {
		return ocNotOptional
	}
	if depth > 32 {
		return ocUnknown
	}
	if ref, ok := obj.(pdfcore.Ref); ok {
		if seen == nil {
			seen = make(map[int]bool)
		}
		if seen[ref.Num] {
			return ocUnknown
		}
		seen[ref.Num] = true
		resolved, err := ev.doc.file.Resolve(obj)
		if err != nil {
			return ocUnknown
		}
		return ev.evaluateResolvedOC(resolved, ref, res, depth, seen)
	}
	return ev.evaluateResolvedOC(obj, pdfcore.Ref{}, res, depth, seen)
}

func (ev *ocEvaluator) evaluateResolvedOC(obj pdfcore.Object, ref pdfcore.Ref, res *resourceState, depth int, seen map[int]bool) ocEvaluation {
	switch value := obj.(type) {
	case pdfcore.Name:
		// A name refers to the Properties resource dictionary at the point of
		// use. This path is used for OCG references in matrices and arrays.
		if res == nil {
			return ocUnknown
		}
		entry, ok := res.lookupEntry("Properties", string(value))
		if !ok {
			return ocUnknown
		}
		return ev.evaluateOC(entry, res, depth+1, seen)
	case pdfcore.Dict:
		if ve, ok := value.Get("VE"); ok {
			return ev.evaluateVisibilityExpression(ve, res, depth+1, seen)
		}
		if ocgs, ok := value.Get("OCGs"); ok {
			return ev.evaluateOCMD(ocgs, value, res, depth+1, seen)
		}
		if typ, _ := value.NameValue("Type"); typ == "OCMD" {
			return ocUnknown
		}
		// An OCG dictionary (Type /OCG is optional in practice).
		if typ, _ := value.NameValue("Type"); typ == "OCG" || value["Name"] != nil {
			return ev.evaluateOCG(ref)
		}
		return ocNotOptional
	default:
		return ocUnknown
	}
}

func (ev *ocEvaluator) evaluateOCG(ref pdfcore.Ref) ocEvaluation {
	if !ev.baseKnown {
		return ocUnknown
	}
	if ref.Num > 0 {
		if ev.onRefs[ref.Num] && ev.offRefs[ref.Num] {
			return ocUnknown
		}
		if ev.onRefs[ref.Num] {
			return ocVisible
		}
		if ev.offRefs[ref.Num] {
			return ocHidden
		}
	}
	if ev.configured && ref.Num == 0 {
		// Direct OCG dictionaries cannot be correlated with the ON/OFF
		// reference lists; fail closed when OCProperties is present.
		return ocUnknown
	}
	if ev.baseOn {
		return ocVisible
	}
	return ocHidden
}

func (ev *ocEvaluator) evaluateOCMD(ocgs pdfcore.Object, cmd pdfcore.Dict, res *resourceState, depth int, seen map[int]bool) ocEvaluation {
	resolved, err := ev.doc.file.Resolve(ocgs)
	if err != nil {
		return ocUnknown
	}
	var members []pdfcore.Object
	switch value := resolved.(type) {
	case pdfcore.Array:
		members = value
	default:
		members = []pdfcore.Object{ocgs}
	}
	if len(members) == 0 {
		return ocUnknown
	}
	states := make([]ocEvaluation, 0, len(members))
	for _, member := range members {
		state := ev.evaluateOC(member, res, depth+1, seen)
		if state == ocNotOptional || state == ocUnknown {
			return ocUnknown
		}
		states = append(states, state)
	}
	policy := "AnyOn"
	if pObj, ok := cmd.Get("P"); ok {
		resolvedP, err := ev.doc.file.Resolve(pObj)
		if err != nil {
			return ocUnknown
		}
		name, ok := resolvedP.(pdfcore.Name)
		if !ok {
			return ocUnknown
		}
		policy = string(name)
	}
	anyOn, allOn := false, true
	anyOff, allOff := false, true
	for _, state := range states {
		if state == ocVisible {
			anyOn = true
			allOff = false
		} else {
			anyOff = true
			allOn = false
		}
	}
	var visible bool
	switch policy {
	case "AllOn":
		visible = allOn
	case "AnyOn":
		visible = anyOn
	case "AllOff":
		visible = allOff
	case "AnyOff":
		visible = anyOff
	default:
		return ocUnknown
	}
	if visible {
		return ocVisible
	}
	return ocHidden
}

func (ev *ocEvaluator) evaluateVisibilityExpression(obj pdfcore.Object, res *resourceState, depth int, seen map[int]bool) ocEvaluation {
	if depth > 32 {
		return ocUnknown
	}
	resolved, err := ev.doc.file.Resolve(obj)
	if err != nil {
		return ocUnknown
	}
	arr, ok := resolved.(pdfcore.Array)
	if !ok || len(arr) == 0 {
		return ocUnknown
	}
	opObj, err := ev.doc.file.Resolve(arr[0])
	if err != nil {
		return ocUnknown
	}
	op, ok := opObj.(pdfcore.Name)
	if !ok {
		return ocUnknown
	}
	if len(arr) < 2 {
		return ocUnknown
	}
	states := make([]ocEvaluation, 0, len(arr)-1)
	for _, item := range arr[1:] {
		state := ev.evaluateOC(item, res, depth+1, seen)
		if state == ocUnknown {
			return ocUnknown
		}
		if state == ocNotOptional {
			// A visibility expression operand must be an OCG/OCMD.
			return ocUnknown
		}
		states = append(states, state)
	}
	switch string(op) {
	case "And":
		for _, state := range states {
			if state != ocVisible {
				return ocHidden
			}
		}
		return ocVisible
	case "Or":
		for _, state := range states {
			if state == ocVisible {
				return ocVisible
			}
		}
		return ocHidden
	case "Not":
		if len(states) != 1 {
			return ocUnknown
		}
		if states[0] == ocVisible {
			return ocHidden
		}
		return ocVisible
	default:
		return ocUnknown
	}
}

// markedContentOC evaluates the optional content property of a BDC operator.
func (ev *ocEvaluator) markedContentOC(op pdfcontent.Operation, res *resourceState) (ocEvaluation, error) {
	if len(op.Operands) < 2 {
		return ocNotOptional, nil
	}
	tag, _ := opName(op, 0)
	prop := op.Operands[1].Value
	switch value := prop.(type) {
	case pdfcore.Name:
		entry, ok := res.lookupEntry("Properties", string(value))
		if !ok {
			if tag == "OC" {
				return ocUnknown, nil
			}
			return ocNotOptional, nil
		}
		return ev.evaluateOC(entry, res, 0, nil), nil
	case pdfcore.Dict:
		if ocObj, ok := value.Get("OC"); ok {
			if pdfcore.IsNull(ocObj) {
				return ocVisible, nil
			}
			return ev.evaluateOC(ocObj, res, 0, nil), nil
		}
		return ev.evaluateOC(value, res, 0, nil), nil
	default:
		return ocNotOptional, nil
	}
}

// xobjectOC evaluates a /OC entry on an XObject stream. The boolean reports
// whether an /OC entry was present at all.
func (ev *ocEvaluator) xobjectOC(stream *pdfcore.Stream, res *resourceState) (ocEvaluation, bool) {
	if stream == nil || stream.Dict == nil {
		return ocNotOptional, false
	}
	obj, ok := stream.Dict.Get("OC")
	if !ok || pdfcore.IsNull(obj) {
		return ocNotOptional, false
	}
	state := ev.evaluateOC(obj, res, 0, nil)
	if state == ocNotOptional {
		state = ocUnknown
	}
	return state, true
}
