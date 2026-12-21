// Package engine implements PDF document orchestration: page geometry, layout
// state, fonts, images, drawing primitives, metadata and final serialization.
package engine

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"strings"
	"time"

	"github.com/IvanDec0/go-pdfgen/internal/core"
	"github.com/IvanDec0/go-pdfgen/internal/font"
	"github.com/IvanDec0/go-pdfgen/internal/image"
)

type extGStateEntry struct {
	resourceName           string
	fillAlpha, strokeAlpha float64
	blend                  core.BlendMode
}

type fontEntry struct {
	key          string
	family       string
	style        string
	resourceName string
	core         *font.CoreFace
	ttf          *font.TrueType
	desc         core.FontDescriptor
	used         bool
}

type imageEntry struct {
	key          string
	resourceName string
	data         *image.Image
	used         bool
}

type page struct {
	number      int
	widthUser   float64
	heightUser  float64
	widthPt     float64
	heightPt    float64
	content     bytes.Buffer
	links       []linkAnnotation
	annotations []core.Annotation
	boxes       map[string][4]float64
	rotation    int
}

type linkAnnotation struct {
	x, y, w, h float64 // user units, top-left origin
	url        string
	page       int
	top        float64
}

type outlineEntry struct {
	level int
	title string
	page  int
	y     float64
}

// Document is a mutable PDF document builder. It is not safe for concurrent
// use; create one Document per goroutine.
type Document struct {
	unitUnit core.Unit
	k        float64

	defOrientation core.Orientation
	defSizeUser    core.Size
	defSizePt      core.Size

	pages   []*page
	current *page

	x, y                      float64
	lMargin, tMargin, rMargin float64
	bMargin                   float64
	cMargin                   float64
	autoPageBreak             bool
	pageBreakTrigger          float64
	compression               bool

	drawColor   core.Color
	fillColor   core.Color
	textColor   core.Color
	lineWidth   float64
	lineCap     core.LineCap
	lineJoin    core.LineJoin
	dash        []float64
	dashPhase   float64
	fillAlpha   float64
	strokeAlpha float64
	blendMode   core.BlendMode
	currentGS   *extGStateEntry
	extGStates  map[string]*extGStateEntry
	gsOrder     []*extGStateEntry

	fonts         map[string]*fontEntry
	fontOrder     []*fontEntry
	currentFont   *fontEntry
	fontSizePt    float64
	currentFamily string
	currentStyle  string

	charSpacing    float64
	wordSpacing    float64
	textRise       float64
	horzScaling    float64
	textRenderMode core.TextRenderMode

	pageLayout     core.PageLayout
	pageMode       core.PageMode
	pageModeSet    bool
	viewerPrefs    core.ViewerPreferences
	hasViewerPrefs bool

	images     map[string]*imageEntry
	imageOrder []*imageEntry

	metadata      core.Metadata
	creationDate  time.Time
	modDate       time.Time
	deterministic bool
	encryption    *core.EncryptionOptions

	headerFunc     func()
	footerFunc     func()
	headerHomeMode bool
	inHeader       bool
	inFooter       bool

	aliasNbPages string
	aliases      map[string]string

	clipDepth    int
	outlines     []outlineEntry
	defPageBoxes map[string][4]float64
	attachments  []core.Attachment
	formFields   []formFieldEntry
	shadings     map[string]*shadingEntry
	shadingOrder []*shadingEntry

	err      error
	closed   bool
	outBytes []byte
}

// New validates cfg and creates a document. Zero-valued optional fields fall
// back to core.DefaultConfig-style defaults where meaningful.
func New(cfg core.Config) (*Document, error) {
	unit := cfg.Unit
	if unit == "" {
		unit = core.UnitMillimeter
	}
	k, ok := unit.Scale()
	if !ok {
		return nil, core.NewError("new document", fmt.Sprintf("unsupported unit %q", unit), core.ErrInvalidOption)
	}
	orientation, ok := normalizeOrientation(cfg.Orientation)
	if !ok {
		return nil, core.NewError("new document", fmt.Sprintf("invalid orientation %q", cfg.Orientation), core.ErrInvalidOption)
	}
	var portraitUser, portraitPt core.Size
	if cfg.CustomSize != nil {
		if !validDimension(cfg.CustomSize.Width) || !validDimension(cfg.CustomSize.Height) {
			return nil, core.NewError("new document", "custom page dimensions must be positive finite values", core.ErrInvalidOption)
		}
		portraitUser = *cfg.CustomSize
		portraitPt = core.Size{Width: portraitUser.Width * k, Height: portraitUser.Height * k}
	} else {
		format := cfg.PageFormat
		if format == "" {
			format = core.PageA4
		}
		size, ok := core.StandardSize(format)
		if !ok {
			return nil, core.NewError("new document", fmt.Sprintf("unknown page format %q", format), core.ErrInvalidOption)
		}
		portraitPt = size
		portraitUser = core.Size{Width: size.Width / k, Height: size.Height / k}
	}

	marginDefault := millimetersToUser(10, k)
	left, top, right := marginDefault, marginDefault, marginDefault
	if cfg.Margins != nil {
		if !validMargin(cfg.Margins.Left) || !validMargin(cfg.Margins.Top) || !validMargin(cfg.Margins.Right) {
			return nil, core.NewError("new document", "margins must be finite non-negative values", core.ErrInvalidOption)
		}
		left, top, right = cfg.Margins.Left, cfg.Margins.Top, cfg.Margins.Right
	}
	bottomMargin := millimetersToUser(20, k)
	if cfg.AutoPageBreakMargin != nil {
		if !validMargin(*cfg.AutoPageBreakMargin) {
			return nil, core.NewError("new document", "auto page break margin must be finite non-negative", core.ErrInvalidOption)
		}
		bottomMargin = *cfg.AutoPageBreakMargin
	}
	autoBreak := true
	if cfg.AutoPageBreak != nil {
		autoBreak = *cfg.AutoPageBreak
	}
	now := time.Now()
	creation, mod := now, now
	if cfg.Deterministic {
		creation = time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
		mod = creation
	}
	d := &Document{
		unitUnit:       unit,
		k:              k,
		defOrientation: orientation,
		defSizeUser:    portraitUser,
		defSizePt:      portraitPt,
		lMargin:        left,
		tMargin:        top,
		rMargin:        right,
		bMargin:        bottomMargin,
		cMargin:        millimetersToUser(1, k),
		autoPageBreak:  autoBreak,
		compression:    cfg.Compression,
		drawColor:      core.Black,
		fillColor:      core.Black,
		textColor:      core.Black,
		lineWidth:      millimetersToUser(0.2, k),
		lineCap:        core.LineCapButt,
		lineJoin:       core.LineJoinMiter,
		fillAlpha:      1,
		strokeAlpha:    1,
		blendMode:      core.BlendNormal,
		extGStates:     make(map[string]*extGStateEntry),
		fonts:          make(map[string]*fontEntry),
		images:         make(map[string]*imageEntry),
		metadata:       cfg.Metadata,
		creationDate:   creation,
		modDate:        mod,
		deterministic:  cfg.Deterministic,
		aliases:        make(map[string]string),
		defPageBoxes:   make(map[string][4]float64),
		fontSizePt:     12,
		horzScaling:    100,
	}
	encryption, err := normalizeEncryptionOptions(cfg.Encryption)
	if err != nil {
		return nil, err
	}
	d.encryption = encryption
	return d, nil
}

func validDimension(v float64) bool {
	return v > 0 && !math.IsNaN(v) && !math.IsInf(v, 0)
}

func validMargin(v float64) bool {
	return v >= 0 && !math.IsNaN(v) && !math.IsInf(v, 0)
}

func millimetersToUser(mm, k float64) float64 {
	return mm * 72.0 / 25.4 / k
}

func normalizeOrientation(o core.Orientation) (core.Orientation, bool) {
	switch strings.ToLower(strings.TrimSpace(string(o))) {
	case "", "p", "portrait":
		return core.Portrait, true
	case "l", "landscape":
		return core.Landscape, true
	default:
		return "", false
	}
}

func normalizeAlign(a core.Align) string {
	s := strings.ToUpper(strings.TrimSpace(string(a)))
	if s == "" {
		return "L"
	}
	return s
}

func orientationSwap(size core.Size, o core.Orientation) core.Size {
	if o == core.Landscape {
		return core.Size{Width: size.Height, Height: size.Width}
	}
	return size
}

// Err returns the first error recorded by the document.
func (d *Document) Err() error {
	if d == nil {
		return core.NewError("document", "nil document", core.ErrInvalidState)
	}
	return d.err
}

func (d *Document) fail(op, message string, cause error) error {
	if d == nil {
		return core.NewError(op, message, cause)
	}
	if d.err != nil {
		return d.err
	}
	d.err = core.NewError(op, message, cause)
	return d.err
}

func (d *Document) failErr(op string, err error) error {
	if d == nil {
		return err
	}
	if d.err != nil {
		return d.err
	}
	if err == nil {
		return nil
	}
	d.err = core.NewError(op, "", err)
	return d.err
}

func (d *Document) ready(op string) bool {
	if d == nil {
		return false
	}
	if d.err != nil {
		return false
	}
	if d.closed {
		d.err = core.NewError(op, "", core.ErrClosed)
		return false
	}
	return true
}

func (d *Document) ensurePage(op string) bool {
	if !d.ready(op) {
		return false
	}
	if d.current == nil {
		if err := d.AddPage(); err != nil {
			d.failErr(op, err)
			return false
		}
	}
	return true
}

func (d *Document) resetStateForPage(p *page) {
	d.x = d.lMargin
	d.y = d.tMargin
	d.pageBreakTrigger = p.heightUser - d.bMargin
}

type docState struct {
	drawColor, fillColor, textColor core.Color
	lineWidth                       float64
	lineCap                         core.LineCap
	lineJoin                        core.LineJoin
	dash                            []float64
	dashPhase                       float64
	fillAlpha, strokeAlpha          float64
	blendMode                       core.BlendMode
	currentGS                       *extGStateEntry
	currentFont                     *fontEntry
	fontSizePt                      float64
	currentFamily                   string
	currentStyle                    string
	charSpacing                     float64
	wordSpacing                     float64
	textRise                        float64
	horzScaling                     float64
	textRenderMode                  core.TextRenderMode
}

func (d *Document) saveState() docState {
	return docState{
		drawColor: d.drawColor, fillColor: d.fillColor, textColor: d.textColor,
		lineWidth: d.lineWidth, lineCap: d.lineCap, lineJoin: d.lineJoin,
		dash: append([]float64(nil), d.dash...), dashPhase: d.dashPhase,
		fillAlpha: d.fillAlpha, strokeAlpha: d.strokeAlpha, blendMode: d.blendMode,
		currentGS: d.currentGS, currentFont: d.currentFont, fontSizePt: d.fontSizePt,
		currentFamily: d.currentFamily, currentStyle: d.currentStyle,
		charSpacing: d.charSpacing, wordSpacing: d.wordSpacing, textRise: d.textRise,
		horzScaling: d.horzScaling, textRenderMode: d.textRenderMode,
	}
}

func (d *Document) restoreState(s docState) {
	d.drawColor, d.fillColor, d.textColor = s.drawColor, s.fillColor, s.textColor
	d.lineWidth, d.lineCap, d.lineJoin = s.lineWidth, s.lineCap, s.lineJoin
	d.dash = append(d.dash[:0], s.dash...)
	d.dashPhase = s.dashPhase
	d.fillAlpha, d.strokeAlpha, d.blendMode = s.fillAlpha, s.strokeAlpha, s.blendMode
	d.currentGS = s.currentGS
	d.currentFont = s.currentFont
	d.fontSizePt = s.fontSizePt
	d.currentFamily, d.currentStyle = s.currentFamily, s.currentStyle
	d.charSpacing, d.wordSpacing, d.textRise = s.charSpacing, s.wordSpacing, s.textRise
	d.horzScaling, d.textRenderMode = s.horzScaling, s.textRenderMode
	// The cursor is intentionally untouched by state restore.
}

// AddPage appends a page using the default size and orientation. Any footer is
// rendered on the previous page first; a configured header is rendered on the
// new page.
func (d *Document) AddPage() error {
	if !d.ready("add page") {
		return d.err
	}
	orientation := d.defOrientation
	return d.addPageWith(orientation, d.defSizePt, true)
}

// AddPageFormat appends a page with an explicit orientation and custom size in
// document units. The size is interpreted as portrait dimensions and swapped
// for landscape.
func (d *Document) AddPageFormat(orientation core.Orientation, size core.Size) error {
	if !d.ready("add page format") {
		return d.err
	}
	o, ok := normalizeOrientation(orientation)
	if !ok {
		return d.fail("add page format", fmt.Sprintf("invalid orientation %q", orientation), core.ErrInvalidOption)
	}
	if !validDimension(size.Width) || !validDimension(size.Height) {
		return d.fail("add page format", "page dimensions must be positive finite values", core.ErrInvalidOption)
	}
	pt := core.Size{Width: size.Width * d.k, Height: size.Height * d.k}
	return d.addPageWith(o, pt, false)
}

func (d *Document) addPageWith(orientation core.Orientation, sizePt core.Size, useDefaultUser bool) error {
	if d.clipDepth > 0 {
		return d.fail("add page", "clip procedure must be explicitly ended", core.ErrInvalidState)
	}
	if d.current != nil {
		state := d.saveState()
		if d.footerFunc != nil {
			d.inFooter = true
			d.footerFunc()
			d.inFooter = false
		}
		d.restoreState(state)
		if d.err != nil {
			return d.err
		}
		if d.clipDepth > 0 {
			return d.fail("add page", "clip procedure must be explicitly ended", core.ErrInvalidState)
		}
	}
	widthPt, heightPt := sizePt.Width, sizePt.Height
	if orientation == core.Landscape {
		widthPt, heightPt = heightPt, widthPt
	}
	widthUser, heightUser := widthPt/d.k, heightPt/d.k
	if useDefaultUser {
		user := orientationSwap(d.defSizeUser, orientation)
		widthUser, heightUser = user.Width, user.Height
		pt := orientationSwap(d.defSizePt, orientation)
		widthPt, heightPt = pt.Width, pt.Height
	}
	return d.appendPage(widthUser, heightUser, widthPt, heightPt)
}

func (d *Document) appendPage(widthUser, heightUser, widthPt, heightPt float64) error {
	p := &page{number: len(d.pages) + 1, widthUser: widthUser, heightUser: heightUser, widthPt: widthPt, heightPt: heightPt}
	if len(d.defPageBoxes) > 0 {
		p.boxes = make(map[string][4]float64, len(d.defPageBoxes))
		for name, box := range d.defPageBoxes {
			p.boxes[name] = box
		}
	}
	d.pages = append(d.pages, p)
	d.current = p
	d.resetStateForPage(p)
	if d.headerFunc != nil {
		state := d.saveState()
		d.inHeader = true
		d.headerFunc()
		d.inHeader = false
		d.restoreState(state)
		if d.headerHomeMode {
			d.x = d.lMargin
			d.y = d.tMargin
		}
	}
	return d.err
}

// PageNo returns the current 1-based page number, or 0 before the first page.
func (d *Document) PageNo() int {
	if d == nil || d.current == nil {
		return 0
	}
	return d.current.number
}

// PageCount returns the number of added pages.
func (d *Document) PageCount() int {
	if d == nil {
		return 0
	}
	return len(d.pages)
}

// PageSize returns the dimensions and unit of the given 1-based page. Invalid
// page numbers return the default page size.
func (d *Document) PageSize(pageNo int) (core.Size, core.Unit) {
	if d == nil {
		return core.Size{}, core.UnitMillimeter
	}
	if pageNo >= 1 && pageNo <= len(d.pages) {
		p := d.pages[pageNo-1]
		return core.Size{Width: p.widthUser, Height: p.heightUser}, d.unitUnit
	}
	return orientationSwap(d.defSizeUser, d.defOrientation), d.unitUnit
}

// SetMargins defines left, top and right margins in document units.
func (d *Document) SetMargins(left, top, right float64) {
	if !d.ready("set margins") {
		return
	}
	if !validMargin(left) || !validMargin(top) || !validMargin(right) {
		d.fail("set margins", "margins must be finite non-negative values", core.ErrInvalidOption)
		return
	}
	d.lMargin, d.tMargin, d.rMargin = left, top, right
}

func (d *Document) SetLeftMargin(margin float64) {
	if d.ready("set left margin") && validMargin(margin) {
		d.lMargin = margin
	}
}

func (d *Document) SetRightMargin(margin float64) {
	if d.ready("set right margin") && validMargin(margin) {
		d.rMargin = margin
	}
}

func (d *Document) SetTopMargin(margin float64) {
	if d.ready("set top margin") && validMargin(margin) {
		d.tMargin = margin
	}
}

// GetMargins returns left, top, right and bottom margins.
func (d *Document) GetMargins() (left, top, right, bottom float64) {
	if d == nil {
		return 0, 0, 0, 0
	}
	return d.lMargin, d.tMargin, d.rMargin, d.bMargin
}

func (d *Document) SetCellMargin(margin float64) {
	if d.ready("set cell margin") && validMargin(margin) {
		d.cMargin = margin
	}
}

func (d *Document) GetCellMargin() float64 {
	if d == nil {
		return 0
	}
	return d.cMargin
}

// SetAutoPageBreak enables automatic page breaks and sets the bottom margin.
func (d *Document) SetAutoPageBreak(auto bool, margin float64) {
	if !d.ready("set auto page break") {
		return
	}
	if !validMargin(margin) {
		d.fail("set auto page break", "margin must be finite non-negative", core.ErrInvalidOption)
		return
	}
	d.autoPageBreak = auto
	d.bMargin = margin
	if d.current != nil {
		d.pageBreakTrigger = d.current.heightUser - d.bMargin
	}
}

func (d *Document) GetAutoPageBreak() (bool, float64) {
	if d == nil {
		return false, 0
	}
	return d.autoPageBreak, d.bMargin
}

func (d *Document) SetCompression(enabled bool) {
	if d.ready("set compression") {
		d.compression = enabled
	}
}

// GetConversionRatio returns points per document unit.
func (d *Document) GetConversionRatio() float64 {
	if d == nil {
		return 1
	}
	return d.k
}

func (d *Document) SetHeaderFunc(fn func()) {
	if d != nil {
		d.headerFunc = fn
	}
}

func (d *Document) SetHeaderFuncMode(fn func(), homeMode bool) {
	if d != nil {
		d.headerFunc = fn
		d.headerHomeMode = homeMode
	}
}

func (d *Document) SetFooterFunc(fn func()) {
	if d != nil {
		d.footerFunc = fn
	}
}

// addPageSameSize breaks the page preserving the current page dimensions and
// orientation. The cursor x is preserved by the caller when needed.
func (d *Document) addPageSameSize() error {
	if d.current == nil {
		return d.AddPage()
	}
	p := d.current
	if d.clipDepth > 0 {
		return d.fail("add page", "clip procedure must be explicitly ended", core.ErrInvalidState)
	}
	state := d.saveState()
	if d.footerFunc != nil {
		d.inFooter = true
		d.footerFunc()
		d.inFooter = false
	}
	d.restoreState(state)
	if d.err != nil {
		return d.err
	}
	return d.appendPage(p.widthUser, p.heightUser, p.widthPt, p.heightPt)
}

// AliasNbPages substitutes alias with the total page count during output. An
// empty alias selects "{nb}".
func (d *Document) AliasNbPages(alias string) {
	if d == nil {
		return
	}
	if alias == "" {
		alias = "{nb}"
	}
	d.aliasNbPages = alias
}

// RegisterAlias registers a text substitution performed on page content at
// output time.
func (d *Document) RegisterAlias(alias, replacement string) {
	if d == nil || alias == "" {
		return
	}
	d.aliases[alias] = replacement
}

func (d *Document) SetDrawColor(color core.Color) {
	if d.ready("set draw color") {
		d.drawColor = color
	}
}

func (d *Document) SetFillColor(color core.Color) {
	if d.ready("set fill color") {
		d.fillColor = color
	}
}

func (d *Document) SetTextColor(color core.Color) {
	if d.ready("set text color") {
		d.textColor = color
	}
}

func (d *Document) GetDrawColor() core.Color {
	if d == nil {
		return core.Black
	}
	return d.drawColor
}
func (d *Document) GetFillColor() core.Color {
	if d == nil {
		return core.Black
	}
	return d.fillColor
}
func (d *Document) GetTextColor() core.Color {
	if d == nil {
		return core.Black
	}
	return d.textColor
}

func (d *Document) SetLineWidth(width float64) {
	if !d.ready("set line width") {
		return
	}
	if width < 0 || math.IsNaN(width) || math.IsInf(width, 0) {
		d.fail("set line width", "line width must be finite and non-negative", core.ErrInvalidOption)
		return
	}
	d.lineWidth = width
}

func (d *Document) GetLineWidth() float64 {
	if d == nil {
		return 0
	}
	return d.lineWidth
}

func (d *Document) SetLineCap(style core.LineCap) {
	if d.ready("set line cap") && style >= core.LineCapButt && style <= core.LineCapSquare {
		d.lineCap = style
	}
}

func (d *Document) SetLineJoin(style core.LineJoin) {
	if d.ready("set line join") && style >= core.LineJoinMiter && style <= core.LineJoinBevel {
		d.lineJoin = style
	}
}

func (d *Document) SetDashPattern(pattern []float64, phase float64) {
	if !d.ready("set dash pattern") {
		return
	}
	if len(pattern) == 0 {
		d.dash = nil
		d.dashPhase = 0
		return
	}
	clean := make([]float64, len(pattern))
	for i, v := range pattern {
		if v < 0 || math.IsNaN(v) || math.IsInf(v, 0) {
			d.fail("set dash pattern", "dash values must be finite and non-negative", core.ErrInvalidOption)
			return
		}
		clean[i] = v
	}
	d.dash = clean
	d.dashPhase = phase
}

// SetAlpha sets fill and stroke constant alpha (0..1) and a blend mode. Values
// outside range are clamped; an unknown blend mode records an error.
func (d *Document) SetAlpha(fillAlpha, strokeAlpha float64, mode core.BlendMode) {
	if !d.ready("set alpha") {
		return
	}
	if math.IsNaN(fillAlpha) || math.IsNaN(strokeAlpha) {
		d.fail("set alpha", "alpha values must be finite numbers", core.ErrInvalidOption)
		return
	}
	if fillAlpha < 0 {
		fillAlpha = 0
	}
	if fillAlpha > 1 {
		fillAlpha = 1
	}
	if strokeAlpha < 0 {
		strokeAlpha = 0
	}
	if strokeAlpha > 1 {
		strokeAlpha = 1
	}
	if mode == "" {
		mode = core.BlendNormal
	}
	key := fmt.Sprintf("%.3f:%.3f:%s", fillAlpha, strokeAlpha, mode)
	if entry, ok := d.extGStates[key]; ok {
		d.fillAlpha, d.strokeAlpha, d.blendMode = fillAlpha, strokeAlpha, mode
		d.currentGS = entry
		return
	}
	entry := &extGStateEntry{
		resourceName: fmt.Sprintf("GS%d", len(d.gsOrder)+1),
		fillAlpha:    fillAlpha, strokeAlpha: strokeAlpha, blend: mode,
	}
	d.extGStates[key] = entry
	d.gsOrder = append(d.gsOrder, entry)
	d.fillAlpha, d.strokeAlpha, d.blendMode = fillAlpha, strokeAlpha, mode
	d.currentGS = entry
}

// SetTitle sets the document title metadata.
func (d *Document) SetTitle(v string) {
	if d != nil && d.ready("set title") {
		d.metadata.Title = v
	}
}
func (d *Document) SetAuthor(v string) {
	if d != nil && d.ready("set author") {
		d.metadata.Author = v
	}
}
func (d *Document) SetSubject(v string) {
	if d != nil && d.ready("set subject") {
		d.metadata.Subject = v
	}
}
func (d *Document) SetKeywords(v string) {
	if d != nil && d.ready("set keywords") {
		d.metadata.Keywords = v
	}
}
func (d *Document) SetCreator(v string) {
	if d != nil && d.ready("set creator") {
		d.metadata.Creator = v
	}
}
func (d *Document) SetProducer(v string) {
	if d != nil && d.ready("set producer") {
		d.metadata.Producer = v
	}
}
func (d *Document) SetLanguage(v string) {
	if d != nil && d.ready("set language") {
		d.metadata.Language = v
	}
}

func (d *Document) SetCreationDate(t time.Time) {
	if d != nil && d.ready("set creation date") && !t.IsZero() {
		d.creationDate = t
	}
}

func (d *Document) SetModificationDate(t time.Time) {
	if d != nil && d.ready("set modification date") && !t.IsZero() {
		d.modDate = t
	}
}

// SetCustomMetadata sets an extra /Key entry in the document info dictionary.
// The key is trimmed; an empty key is rejected.
func (d *Document) SetCustomMetadata(key, value string) {
	if !d.ready("set custom metadata") {
		return
	}
	key = strings.TrimSpace(key)
	if key == "" {
		d.fail("set custom metadata", "key is required", core.ErrInvalidOption)
		return
	}
	if d.metadata.Custom == nil {
		d.metadata.Custom = make(map[string]string)
	}
	d.metadata.Custom[key] = value
}

// GetCustomMetadata returns a custom metadata entry.
func (d *Document) GetCustomMetadata(key string) (string, bool) {
	if d == nil || d.metadata.Custom == nil {
		return "", false
	}
	value, ok := d.metadata.Custom[strings.TrimSpace(key)]
	return value, ok
}

// SetCharSpacing sets the extra character spacing (Tc) in document units.
func (d *Document) SetCharSpacing(spacing float64) {
	if !d.ready("set char spacing") {
		return
	}
	if math.IsNaN(spacing) || math.IsInf(spacing, 0) {
		d.fail("set char spacing", "spacing must be finite", core.ErrInvalidOption)
		return
	}
	d.charSpacing = spacing
}

// GetCharSpacing returns the current character spacing in document units.
func (d *Document) GetCharSpacing() float64 {
	if d == nil {
		return 0
	}
	return d.charSpacing
}

// SetWordSpacing sets the extra word spacing (Tw) in document units.
func (d *Document) SetWordSpacing(spacing float64) {
	if !d.ready("set word spacing") {
		return
	}
	if math.IsNaN(spacing) || math.IsInf(spacing, 0) {
		d.fail("set word spacing", "spacing must be finite", core.ErrInvalidOption)
		return
	}
	d.wordSpacing = spacing
}

// GetWordSpacing returns the current word spacing in document units.
func (d *Document) GetWordSpacing() float64 {
	if d == nil {
		return 0
	}
	return d.wordSpacing
}

// SetTextRise raises (positive) or lowers (negative) text in document units.
func (d *Document) SetTextRise(rise float64) {
	if !d.ready("set text rise") {
		return
	}
	if math.IsNaN(rise) || math.IsInf(rise, 0) {
		d.fail("set text rise", "rise must be finite", core.ErrInvalidOption)
		return
	}
	d.textRise = rise
}

// GetTextRise returns the current text rise in document units.
func (d *Document) GetTextRise() float64 {
	if d == nil {
		return 0
	}
	return d.textRise
}

// SetHorzScaling sets the horizontal text scaling percentage (Tz). Values must
// be positive and finite; 100 is the default.
func (d *Document) SetHorzScaling(percent float64) {
	if !d.ready("set horizontal scaling") {
		return
	}
	if percent <= 0 || math.IsNaN(percent) || math.IsInf(percent, 0) {
		d.fail("set horizontal scaling", "scaling must be positive and finite", core.ErrInvalidOption)
		return
	}
	d.horzScaling = percent
}

// GetHorzScaling returns the current horizontal scaling percentage.
func (d *Document) GetHorzScaling() float64 {
	if d == nil {
		return 100
	}
	if d.horzScaling <= 0 {
		return 100
	}
	return d.horzScaling
}

// SetTextRenderMode selects how text is painted (fill, stroke, invisible...).
func (d *Document) SetTextRenderMode(mode core.TextRenderMode) {
	if !d.ready("set text render mode") {
		return
	}
	if mode < core.TextRenderFill || mode > core.TextRenderClip {
		d.fail("set text render mode", "unknown text render mode", core.ErrInvalidOption)
		return
	}
	d.textRenderMode = mode
}

// GetTextRenderMode returns the current text render mode.
func (d *Document) GetTextRenderMode() core.TextRenderMode {
	if d == nil {
		return core.TextRenderFill
	}
	return d.textRenderMode
}

func validPageLayout(layout core.PageLayout) bool {
	switch layout {
	case core.PageLayoutSinglePage, core.PageLayoutOneColumn, core.PageLayoutTwoColumnLeft,
		core.PageLayoutTwoColumnRight, core.PageLayoutTwoPageLeft, core.PageLayoutTwoPageRight:
		return true
	default:
		return false
	}
}

// SetPageLayout sets the viewer /PageLayout preference.
func (d *Document) SetPageLayout(layout core.PageLayout) error {
	if !d.ready("set page layout") {
		return d.err
	}
	if !validPageLayout(layout) {
		return d.fail("set page layout", fmt.Sprintf("unknown page layout %q", layout), core.ErrInvalidOption)
	}
	d.pageLayout = layout
	return nil
}

func validPageMode(mode core.PageMode) bool {
	switch mode {
	case core.PageModeUseNone, core.PageModeUseOutlines, core.PageModeUseThumbs,
		core.PageModeFullScreen, core.PageModeUseOC, core.PageModeUseAttachments:
		return true
	default:
		return false
	}
}

// SetPageMode sets the viewer initial /PageMode, overriding the default
// UseOutlines behavior when bookmarks are present.
func (d *Document) SetPageMode(mode core.PageMode) error {
	if !d.ready("set page mode") {
		return d.err
	}
	if !validPageMode(mode) {
		return d.fail("set page mode", fmt.Sprintf("unknown page mode %q", mode), core.ErrInvalidOption)
	}
	d.pageMode = mode
	d.pageModeSet = true
	return nil
}

// SetViewerPreferences sets the catalog /ViewerPreferences dictionary.
func (d *Document) SetViewerPreferences(prefs core.ViewerPreferences) {
	if !d.ready("set viewer preferences") {
		return
	}
	if prefs.NonFullScreenPageMode != "" && !validPageMode(prefs.NonFullScreenPageMode) {
		d.fail("set viewer preferences", fmt.Sprintf("unknown page mode %q", prefs.NonFullScreenPageMode), core.ErrInvalidOption)
		return
	}
	d.viewerPrefs = prefs
	d.hasViewerPrefs = true
}

// SetPageRotation sets the /Rotate value (multiple of 90 degrees) on the
// current page.
func (d *Document) SetPageRotation(degrees int) {
	if !d.ensurePage("set page rotation") {
		return
	}
	degrees %= 360
	if degrees < 0 {
		degrees += 360
	}
	if degrees%90 != 0 {
		d.fail("set page rotation", "rotation must be a multiple of 90 degrees", core.ErrInvalidOption)
		return
	}
	d.current.rotation = degrees
}

// Bytes finalizes and returns the PDF document bytes. Calling Bytes multiple
// times returns the cached output.
func (d *Document) Bytes() ([]byte, error) {
	if d == nil {
		return nil, core.NewError("bytes", "nil document", core.ErrInvalidState)
	}
	if d.err != nil {
		return nil, d.err
	}
	if d.outBytes != nil {
		return append([]byte(nil), d.outBytes...), nil
	}
	data, err := d.finalize()
	if err != nil {
		if d.err == nil {
			d.err = err
		}
		return nil, err
	}
	d.outBytes = data
	d.closed = true
	return append([]byte(nil), data...), nil
}

// Output finalizes the document and writes it to w. w remains open.
func (d *Document) Output(w io.Writer) error {
	if w == nil {
		return d.fail("output", "nil writer", core.ErrOutput)
	}
	data, err := d.Bytes()
	if err != nil {
		return err
	}
	if _, err := w.Write(data); err != nil {
		return d.failErr("output", fmt.Errorf("%w: %v", core.ErrOutput, err))
	}
	return nil
}

// OutputFileAndClose finalizes the document and writes it to path, creating or
// truncating the file.
func (d *Document) OutputFileAndClose(path string) error {
	if strings.TrimSpace(path) == "" {
		return d.fail("output file", "path is empty", core.ErrOutput)
	}
	data, err := d.Bytes()
	if err != nil {
		return err
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return d.failErr("output file", fmt.Errorf("%w: %v", core.ErrOutput, err))
	}
	return nil
}

// SaveFile is an alias for OutputFileAndClose.
func (d *Document) SaveFile(path string) error { return d.OutputFileAndClose(path) }

// BytesNoError is a convenience for callers that already checked Err.
func (d *Document) bytesOrError() ([]byte, error) {
	if d.err != nil {
		return nil, d.err
	}
	if d.closed && d.outBytes != nil {
		return d.outBytes, nil
	}
	return nil, errors.New("pdfgen: not finalized")
}
