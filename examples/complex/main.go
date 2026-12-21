// Command complex generates a rich four-page PDF exercising most go-pdfgen
// features: gradients, embedded TrueType fonts (or core-font fallback),
// transparent PNG logos, embedded chart images, paginated tables, vector bar
// charts, Code128 barcodes, rotated text, links, bookmarks, annotations,
// interactive AcroForm fields and an embedded attachment.
//
// Pass an output path as the first argument or it writes complex.pdf.
package main

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"

	"github.com/IvanDec0/go-pdfgen/pdfgen"
)

func main() {
	out := "complex.pdf"
	if len(os.Args) > 1 {
		out = os.Args[1]
	}
	pages, err := generateComplexPDF(out, makeChartPNG(), makeLogoPNG())
	if err != nil {
		fatal(err)
	}
	fmt.Printf("wrote %s (%d pages)\n", out, pages)
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}

func loadEmbeddedFont() (regular, bold []byte, ok bool) {
	candidates := [][2]string{
		{"/usr/share/fonts/TTF/DejaVuSans.ttf", "/usr/share/fonts/TTF/DejaVuSans-Bold.ttf"},
		{"/usr/share/fonts/truetype/dejavu/DejaVuSans.ttf", "/usr/share/fonts/truetype/dejavu/DejaVuSans-Bold.ttf"},
		{"/usr/share/fonts/dejavu/DejaVuSans.ttf", "/usr/share/fonts/dejavu/DejaVuSans-Bold.ttf"},
		{"/usr/share/fonts/dejavu-sans-fonts/DejaVuSans.ttf", "/usr/share/fonts/dejavu-sans-fonts/DejaVuSans-Bold.ttf"},
		{"/Library/Fonts/Arial.ttf", "/Library/Fonts/Arial Bold.ttf"},
		{`C:\Windows\Fonts\arial.ttf`, `C:\Windows\Fonts\arialbd.ttf`},
	}
	for _, pair := range candidates {
		regularData, errRegular := os.ReadFile(pair[0])
		boldData, errBold := os.ReadFile(pair[1])
		if errRegular == nil && errBold == nil {
			return regularData, boldData, true
		}
	}
	return nil, nil, false
}

func encodePNG(img image.Image) []byte {
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		panic(err)
	}
	return buf.Bytes()
}

func fillRect(img *image.RGBA, x, y, w, h int, c color.RGBA) {
	for yy := y; yy < y+h; yy++ {
		if yy < 0 || yy >= img.Bounds().Dy() {
			continue
		}
		for xx := x; xx < x+w; xx++ {
			if xx < 0 || xx >= img.Bounds().Dx() {
				continue
			}
			img.SetRGBA(xx, yy, c)
		}
	}
}

func fillGradientRect(img *image.RGBA, x, y, w, h int, top, bottom color.RGBA) {
	for yy := 0; yy < h; yy++ {
		t := float64(yy) / float64(maxInt(1, h-1))
		c := color.RGBA{
			R: uint8(float64(top.R)*(1-t) + float64(bottom.R)*t),
			G: uint8(float64(top.G)*(1-t) + float64(bottom.G)*t),
			B: uint8(float64(top.B)*(1-t) + float64(bottom.B)*t),
			A: 255,
		}
		fillRect(img, x, y+yy, w, 1, c)
	}
}

func fillCircle(img *image.RGBA, cx, cy, r float64, c color.RGBA) {
	for yy := int(cy - r - 1); yy <= int(cy+r+1); yy++ {
		for xx := int(cx - r - 1); xx <= int(cx+r+1); xx++ {
			if xx < 0 || yy < 0 || xx >= img.Bounds().Dx() || yy >= img.Bounds().Dy() {
				continue
			}
			dx, dy := float64(xx)-cx, float64(yy)-cy
			dist := math.Hypot(dx, dy)
			if dist <= r {
				alpha := 1.0
				if dist > r-1.5 {
					alpha = (r - dist) / 1.5
				}
				if alpha <= 0 {
					continue
				}
				old := img.RGBAAt(xx, yy)
				blend := func(a, b uint8) uint8 { return uint8(float64(b)*alpha + float64(a)*(1-alpha)) }
				if old.A == 0 {
					img.SetRGBA(xx, yy, color.RGBA{c.R, c.G, c.B, uint8(255 * alpha)})
				} else {
					img.SetRGBA(xx, yy, color.RGBA{blend(old.R, c.R), blend(old.G, c.G), blend(old.B, c.B), uint8(math.Max(float64(old.A), 255*alpha))})
				}
			}
		}
	}
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func drawLine(img *image.RGBA, x0, y0, x1, y1 float64, width float64, c color.RGBA) {
	steps := int(math.Max(math.Abs(x1-x0), math.Abs(y1-y0))) + 1
	for i := 0; i <= steps; i++ {
		t := float64(i) / float64(steps)
		x := x0 + (x1-x0)*t
		y := y0 + (y1-y0)*t
		fillCircle(img, x, y, width/2, c)
	}
}

// makeChartPNG draws a clean two-series bar chart with a trend line and a
// legend, suitable for embedding in both DOCX and PDF documents.
func makeChartPNG() []byte {
	const w, h = 960, 420
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	fillRect(img, 0, 0, w, h, color.RGBA{250, 251, 253, 255})

	navyTop := color.RGBA{35, 90, 145, 255}
	navyBottom := color.RGBA{20, 58, 96, 255}
	tealTop := color.RGBA{64, 184, 166, 255}
	tealBottom := color.RGBA{32, 119, 109, 255}
	orange := color.RGBA{242, 153, 74, 255}
	grid := color.RGBA{228, 234, 242, 255}
	axis := color.RGBA{150, 163, 178, 255}

	// Plot area and horizontal grid lines.
	left, right, top, bottom := 72, 42, 56, 68
	plotW := w - left - right
	plotH := h - top - bottom
	for i := 0; i <= 4; i++ {
		y := top + plotH - i*plotH/4
		fillRect(img, left, y, plotW, 1, grid)
	}
	fillRect(img, left, top+plotH, plotW, 2, axis)
	fillRect(img, left, top, 2, plotH+2, axis)

	seriesA := []float64{52, 64, 58, 78, 86, 95}
	seriesB := []float64{34, 40, 38, 46, 50, 55}
	groups := len(seriesA)
	groupW := float64(plotW) / float64(groups)
	barW := 34
	gap := 12
	topYs := make([]float64, groups)
	for i := 0; i < groups; i++ {
		center := float64(left) + groupW*(float64(i)+0.5)
		xA := int(center) - barW - gap/2
		xB := int(center) + gap/2
		hA := int(seriesA[i] / 100.0 * float64(plotH))
		hB := int(seriesB[i] / 100.0 * float64(plotH))
		yA := top + plotH - hA
		yB := top + plotH - hB
		fillGradientRect(img, xA, yA, barW, hA, navyTop, navyBottom)
		fillGradientRect(img, xB, yB, barW, hB, tealTop, tealBottom)
		topYs[i] = float64(yA)
	}
	// Trend line through primary series.
	for i := 0; i < groups-1; i++ {
		center := float64(left) + groupW*(float64(i)+0.5)
		center2 := float64(left) + groupW*(float64(i+1)+0.5)
		drawLine(img, center-8, topYs[i]-6, center2-8, topYs[i+1]-6, 3, orange)
	}
	for i := 0; i < groups; i++ {
		center := float64(left) + groupW*(float64(i)+0.5)
		fillCircle(img, center-8, topYs[i]-6, 5, orange)
	}
	// Legend swatches in the top-right of the plot area.
	legendY := top + 12
	lx := w - right - 180
	fillGradientRect(img, lx, legendY, 22, 14, navyTop, navyBottom)
	fillGradientRect(img, lx+58, legendY, 22, 14, tealTop, tealBottom)
	drawLine(img, float64(lx+116), float64(legendY+7), float64(lx+140), float64(legendY+7), 3, orange)
	return encodePNG(img)
}

// makeLogoPNG draws a transparent circular gradient badge with a simple white
// chart mark, exercising PNG alpha soft masks.
func makeLogoPNG() []byte {
	const size = 240
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	cx, cy := float64(size)/2, float64(size)/2
	radius := float64(size)/2 - 6
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			dx, dy := float64(x)-cx, float64(y)-cy
			dist := math.Hypot(dx, dy)
			if dist > radius+1 {
				continue
			}
			alpha := 1.0
			if dist > radius-1.5 {
				alpha = (radius + 1 - dist) / 2.5
				if alpha > 1 {
					alpha = 1
				}
				if alpha < 0 {
					alpha = 0
				}
			}
			t := float64(x+y) / float64(2*size-2)
			r := uint8(24 + (12-24)*t)
			g := uint8(128 + (82-128)*t)
			b := uint8(196 + (140-196)*t)
			img.SetRGBA(x, y, color.RGBA{r, g, b, uint8(255 * alpha)})
		}
	}
	white := color.RGBA{255, 255, 255, 255}
	// Three white bars and a baseline.
	fillRect(img, 76, 132, 26, 48, white)
	fillRect(img, 108, 104, 26, 76, white)
	fillRect(img, 140, 76, 26, 104, white)
	fillRect(img, 70, 182, 102, 6, white)
	return encodePNG(img)
}

func generateComplexPDF(path string, chartPNG, logoPNG []byte) (int, error) {
	options := []pdfgen.Option{
		pdfgen.WithUnit(pdfgen.UnitMillimeter),
		pdfgen.WithPageFormat(pdfgen.PageA4),
		pdfgen.WithOrientation(pdfgen.Portrait),
		pdfgen.WithMargins(15, 18, 15),
		pdfgen.WithAutoPageBreak(true, 20),
		pdfgen.WithDeterministicOutput(true),
		pdfgen.WithMetadata(pdfgen.Metadata{
			Title:    "Annual Operations Review 2026",
			Author:   "Northwind Strategy Office",
			Subject:  "Fiscal year 2026 operations and financial review",
			Keywords: "strategy, operations, finance, FY2026",
			Creator:  "go-pdfgen example",
			Language: "en-US",
		}),
	}
	doc, err := pdfgen.New(options...)
	if err != nil {
		return 0, err
	}

	fontFamily := "Helvetica"
	hasEmbeddedFont := false
	if regularData, boldData, ok := loadEmbeddedFont(); ok {
		if err := doc.AddUTF8FontFromBytes("Embedded", "", regularData); err != nil {
			return 0, err
		}
		if err := doc.AddUTF8FontFromBytes("Embedded", "B", boldData); err != nil {
			return 0, err
		}
		fontFamily = "Embedded"
		hasEmbeddedFont = true
	}
	if err := doc.RegisterImageBytes("logo", logoPNG, pdfgen.ImageOptions{ImageType: pdfgen.ImageTypePNG}); err != nil {
		return 0, err
	}
	if err := doc.RegisterImageBytes("chart", chartPNG, pdfgen.ImageOptions{ImageType: pdfgen.ImageTypePNG, ReadDPI: true}); err != nil {
		return 0, err
	}

	navy := pdfgen.RGB(31, 78, 121)
	deepNavy := pdfgen.RGB(23, 58, 92)
	teal := pdfgen.RGB(46, 155, 143)
	orange := pdfgen.RGB(242, 153, 74)
	muted := pdfgen.RGB(91, 107, 122)
	bodyColor := pdfgen.RGB(27, 39, 51)
	gridColor := pdfgen.RGB(223, 231, 240)
	blueGray := pdfgen.RGB(210, 220, 230)
	lightFill := pdfgen.RGB(244, 248, 252)

	doc.SetPageMode(pdfgen.PageModeUseOutlines)
	_ = doc.SetPageLayout(pdfgen.PageLayoutSinglePage)
	doc.SetViewerPreferences(pdfgen.ViewerPreferences{FitWindow: true, DisplayDocTitle: true})
	doc.SetCustomMetadata("Department", "Strategy")
	doc.SetProducer("go-pdfgen example")
	doc.AliasNbPages("{nb}")

	// Running header line and small label.
	doc.SetHeaderFuncMode(func() {
		if err := doc.SetFont(fontFamily, "", 7.5); err != nil {
			return
		}
		doc.SetTextColor(muted)
		doc.Text(15, 11, "NORTHWIND OPERATIONS  ·  FY2026 ANNUAL REVIEW")
		w := doc.GetStringWidth("CONFIDENTIAL")
		doc.Text(195-w, 11, "CONFIDENTIAL")
		doc.SetDrawColor(blueGray)
		doc.SetLineWidth(0.25)
		doc.Line(15, 14.5, 195, 14.5)
	}, true)

	// Running footer with page count alias.
	doc.SetFooterFunc(func() {
		if err := doc.SetFont(fontFamily, "", 7.5); err != nil {
			return
		}
		doc.SetTextColor(muted)
		doc.SetXY(15, -15)
		doc.CellFormat(0, 5, "Northwind Operations  ·  Internal distribution only", pdfgen.CellOptions{Align: pdfgen.AlignLeft})
		doc.SetXY(-55, -15)
		doc.CellFormat(40, 5, fmt.Sprintf("Page %d of {nb}", doc.PageNo()), pdfgen.CellOptions{Align: pdfgen.AlignRight})
	})

	// ---------------- Page 1: executive summary ----------------
	if err := doc.AddPage(); err != nil {
		return 0, err
	}
	doc.AddBookmark(0, "Executive Summary", 1, 20)

	// Gradient header band.
	if err := doc.GradientRect(15, 20, 180, 38, pdfgen.Gradient{
		Kind: pdfgen.GradientLinear,
		X1:   15, Y1: 20, X2: 195, Y2: 58,
		Stops: []pdfgen.GradientStop{
			{Offset: 0, Color: deepNavy},
			{Offset: 0.55, Color: pdfgen.RGB(34, 120, 146)},
			{Offset: 1, Color: teal},
		},
		Extend: true,
	}); err != nil {
		return 0, err
	}
	if err := doc.ImageOptions("logo", 171, 30, 18, 0, false, pdfgen.ImageOptions{}); err != nil {
		return 0, err
	}
	if err := doc.SetFont(fontFamily, "B", 21); err != nil {
		return 0, err
	}
	doc.SetTextColor(pdfgen.White)
	doc.Text(22, 37, "Annual Operations Review")
	if err := doc.SetFont(fontFamily, "", 9.5); err != nil {
		return 0, err
	}
	doc.SetTextColor(pdfgen.RGB(225, 238, 245))
	doc.Text(22, 46.5, "Fiscal Year 2026  ·  Strategy & Operations Office")

	if err := doc.SetFont(fontFamily, "", 8.5); err != nil {
		return 0, err
	}
	doc.SetTextColor(muted)
	doc.Text(15, 65, "Prepared by the Strategy Office  ·  31 December 2026  ·  Internal distribution only")

	if err := doc.SetFont(fontFamily, "B", 14); err != nil {
		return 0, err
	}
	doc.SetTextColor(navy)
	doc.Text(15, 76, "Executive Summary")
	doc.SetFillColor(teal)
	doc.Rect(15, 79, 26, 1.1, pdfgen.PaintFill)

	if err := doc.SetFont(fontFamily, "", 10); err != nil {
		return 0, err
	}
	doc.SetTextColor(bodyColor)
	doc.SetXY(15, 84)
	doc.MultiCell(108, 5.4, "Northwind delivered record revenue in FY2026, growing 12.4% year over year while expanding operating margin by 180 basis points. Growth was broad-based across enterprise, mid-market and public-sector segments, and net revenue retention reached 118%.", pdfgen.MultiCellOptions{Align: pdfgen.AlignJustify})

	// At-a-glance metric card.
	doc.SetFillColor(pdfgen.RGB(238, 245, 252))
	doc.SetDrawColor(pdfgen.RGB(199, 216, 232))
	doc.SetLineWidth(0.3)
	doc.RoundedRect(130, 82, 65, 46, 2.5, "", pdfgen.PaintFillStroke)
	if err := doc.SetFont(fontFamily, "B", 8.5); err != nil {
		return 0, err
	}
	doc.SetTextColor(navy)
	doc.Text(135, 90, "AT A GLANCE")
	doc.SetDrawColor(blueGray)
	doc.SetLineWidth(0.2)
	doc.Line(135, 93, 190, 93)
	metrics := [][2]string{
		{"Revenue", "$48.2M"},
		{"Gross margin", "63.4%"},
		{"Net retention", "118%"},
		{"New enterprise logos", "42"},
	}
	for i, metric := range metrics {
		y := 100.0 + float64(i)*8.5
		if err := doc.SetFont(fontFamily, "", 8); err != nil {
			return 0, err
		}
		doc.SetTextColor(muted)
		doc.Text(135, y, metric[0])
		if err := doc.SetFont(fontFamily, "B", 9.5); err != nil {
			return 0, err
		}
		doc.SetTextColor(bodyColor)
		drawRightText(doc, 190, y, metric[1])
	}

	// Embedded PNG chart (with caption).
	if err := doc.ImageOptions("chart", 15, 134, 180, 0, false, pdfgen.ImageOptions{}); err != nil {
		return 0, err
	}
	if err := doc.SetFont(fontFamily, "", 7.5); err != nil {
		return 0, err
	}
	doc.SetTextColor(muted)
	doc.Text(15, 219.5, "Figure 1 — Quarterly revenue (navy), operating costs (teal) and trend line (orange), Q1–Q6.")

	// Barcode and document links.
	if err := doc.Code128(15, 232, "NW-OPS-2026-ANNUAL", pdfgen.BarcodeOptions{
		Width: 56, Height: 11, ShowText: true,
		FontFamily: fontFamily, FontSize: 7.5, Color: deepNavy,
	}); err != nil {
		return 0, err
	}
	if err := doc.SetFont(fontFamily, "", 8.5); err != nil {
		return 0, err
	}
	doc.SetTextColor(bodyColor)
	doc.Text(82, 236, "Document ID: NW-OPS-2026-ANNUAL")
	linkText := "Dashboard: https://example.com/reports/fy2026"
	doc.Text(82, 243, linkText)
	linkWidth := doc.GetStringWidth(linkText)
	doc.LinkString(82, 239.5, linkWidth, 5, "https://example.com/reports/fy2026")
	if err := doc.SetFont(fontFamily, "", 8); err != nil {
		return 0, err
	}
	doc.SetTextColor(muted)
	unicodeLine := "Café — Gestión 2026 — ñandú · €"
	if hasEmbeddedFont {
		unicodeLine += " · Привет"
	}
	doc.Text(82, 250, unicodeLine)

	// Slim vertical label in the right margin, drawn with rotated text.
	if err := doc.SetFont(fontFamily, "", 6.5); err != nil {
		return 0, err
	}
	doc.SetTextColor(pdfgen.RGB(175, 186, 198))
	doc.TextRotated(202, 160, 90, "NORTHWIND  ·  INTERNAL  ·  FY2026")

	// ---------------- Page 2: performance and table ----------------
	if err := doc.AddPage(); err != nil {
		return 0, err
	}
	doc.AddBookmark(0, "Performance by Segment", doc.PageNo(), 20)
	if err := doc.SetFont(fontFamily, "B", 14); err != nil {
		return 0, err
	}
	doc.SetTextColor(navy)
	doc.Text(15, 32, "Performance by Segment")
	doc.SetFillColor(teal)
	doc.Rect(15, 35, 26, 1.1, pdfgen.PaintFill)

	if err := doc.SetFont(fontFamily, "", 9.5); err != nil {
		return 0, err
	}
	doc.SetTextColor(bodyColor)
	doc.SetXY(15, 41)
	doc.MultiCell(180, 5.2, "Revenue accelerated through the second half as sales productivity improved and expansion bookings converted. Quarterly revenue consistently outpaced operating costs, expanding operating leverage.", pdfgen.MultiCellOptions{Align: pdfgen.AlignLeft})

	drawNativeChart(doc, fontFamily, navy, deepNavy, teal, orange, muted, gridColor, blueGray)

	if err := doc.SetFont(fontFamily, "", 8); err != nil {
		return 0, err
	}
	doc.SetTextColor(muted)
	doc.Text(15, 130, "Table 1 — Selected product lines (sorted by revenue, FY2026).")

	style := pdfgen.DefaultTableStyle()
	style.FontFamily = fontFamily
	style.FontStyle = ""
	style.FontSize = 8.5
	style.HeaderFontFamily = fontFamily
	style.HeaderFontStyle = "B"
	style.HeaderFontSize = 8.5
	style.HeaderFill = deepNavy
	style.HeaderTextColor = pdfgen.White
	style.RowFill = pdfgen.White
	style.Zebra = true
	style.ZebraFill = pdfgen.RGB(242, 246, 250)
	style.TextColor = bodyColor
	style.BorderColor = pdfgen.RGB(205, 216, 228)
	style.BorderWidth = 0.2
	style.Padding = 1.6
	style.LineHeight = 1.18

	headers := []string{"Product", "Description", "Units", "Revenue", "Margin"}
	products := []struct {
		name, desc string
		units      int
		revenue    int
		margin     string
	}{
		{"Platform Enterprise", "Annual cloud platform subscription with priority support and security review.", 132, 486000, "68.2%"},
		{"Platform Mid-Market", "Cloud platform bundle for growing teams with guided onboarding.", 248, 214000, "64.5%"},
		{"Data Studio Pro", "Interactive analytics workspace with governed datasets and sharing.", 164, 189500, "66.1%"},
		{"Data Studio Team", "Collaborative analytics package for departmental teams.", 221, 132000, "62.8%"},
		{"Workflow Automation", "Visual process builder with approvals, SLAs and audit history.", 96, 118000, "61.4%"},
		{"Customer Insights", "NPS, journey analytics and churn risk dashboards.", 88, 97400, "63.0%"},
		{"Partner Portal", "Channel enablement, deal registration and co-sell workspaces.", 54, 82300, "59.7%"},
		{"API Gateway Plus", "High-volume API management with rate limits and observability.", 310, 76800, "60.2%"},
		{"Compliance Pack", "Policy templates, evidence collection and retention controls.", 119, 65400, "64.8%"},
		{"Secure File Transfer", "Encrypted managed transfer with external guest access.", 402, 59100, "57.9%"},
		{"Single Sign-On", "SAML and OIDC federation with SCIM directory sync.", 511, 54600, "71.2%"},
		{"Audit Trail", "Immutable activity logs with export and retention rules.", 287, 49800, "66.7%"},
		{"Sandbox Environments", "Isolated staging workspaces refreshed from production templates.", 143, 44200, "58.4%"},
		{"Mobile Approvals", "Approval queues and notifications for iOS and Android.", 198, 38900, "55.1%"},
		{"Localization Add-on", "Additional languages, regional formats and translated UI packs.", 77, 35100, "52.6%"},
		{"Advanced Reporting", "Scheduled reports, branded templates and PDF export.", 265, 32700, "61.8%"},
		{"Connector Library", "Managed integrations for CRM, ERP, billing and data warehouses.", 189, 29800, "60.5%"},
		{"Archive Storage", "Long-term encrypted archive with legal hold support.", 224, 26400, "54.3%"},
		{"Premium Support", "24x7 support with named technical account manager.", 63, 23100, "49.8%"},
		{"Training Credits", "Instructor-led workshops and self-paced enablement paths.", 145, 19700, "47.5%"},
		{"Usage Analytics", "Consumption dashboards and cost allocation by workspace.", 176, 17200, "62.0%"},
		{"Developer Toolkit", "SDKs, sandbox keys, webhooks and CLI utilities.", 301, 14900, "58.9%"},
		{"Document Templates", "Reusable contract and proposal templates with merge fields.", 92, 12300, "56.4%"},
		{"Event Streaming", "Near real-time domain events with replay and filtering.", 41, 10100, "53.2%"},
		{"Identity Governance", "Access reviews, entitlement policies and certification campaigns.", 73, 8900, "59.4%"},
		{"Data Residency Pack", "Regional storage pinning and cross-border access controls.", 58, 8200, "57.1%"},
		{"Incident Response", "On-call rotations, escalation policies and postmortems.", 64, 7600, "61.3%"},
		{"Contract Intelligence", "Clause extraction, renewal alerts and obligation tracking.", 37, 6900, "54.8%"},
		{"Supplier Portal", "Vendor onboarding, document collection and risk scoring.", 112, 6400, "55.9%"},
		{"Usage Alerts", "Threshold notifications and automated spend guardrails.", 205, 5900, "63.2%"},
		{"Executive Briefings", "Quarterly business reviews and tailored adoption plans.", 29, 5400, "51.7%"},
		{"Integration Support", "Hands-on connector configuration and validation packages.", 81, 4800, "49.5%"},
		{"Regional Hosting", "Dedicated regional infrastructure and latency routing.", 26, 4300, "56.8%"},
		{"Mobile Admin", "Workspace administration and approval actions on mobile.", 94, 3900, "58.2%"},
		{"Custom Domains", "Branded portal domains with managed TLS certificates.", 67, 3400, "61.6%"},
		{"Legacy Migration", "Guided data migration and validation for older workspaces.", 22, 2900, "46.9%"},
	}
	rows := make([][]string, 0, len(products))
	for _, p := range products {
		rows = append(rows, []string{
			p.name, p.desc,
			fmt.Sprintf("%d", p.units),
			fmt.Sprintf("$%d", p.revenue),
			p.margin,
		})
	}
	doc.SetXY(15, 134)
	if err := doc.Table(headers, rows, pdfgen.TableOptions{
		Columns: []pdfgen.TableColumn{
			{Width: 31, Align: pdfgen.AlignLeft},
			{Align: pdfgen.AlignLeft},
			{Width: 15, Align: pdfgen.AlignRight},
			{Width: 23, Align: pdfgen.AlignRight},
			{Width: 18, Align: pdfgen.AlignRight},
		},
		Style:        &style,
		RepeatHeader: true,
	}); err != nil {
		return 0, err
	}
	doc.SetTextColor(muted)
	if err := doc.SetFont(fontFamily, "", 7.5); err != nil {
		return 0, err
	}
	doc.SetXY(15, doc.GetY()+4)
	doc.MultiCell(180, 4.4, "Figures are unaudited management estimates. Product lines with revenue below $15k are included for completeness and are not individually material.", pdfgen.MultiCellOptions{Align: pdfgen.AlignLeft})
	drawInsightCards(doc, fontFamily, doc.GetY()+7, navy, teal, blueGray, muted, bodyColor, gridColor)

	// ---------------- Final page: forms, annotations, attachments ----------------
	if err := doc.AddPage(); err != nil {
		return 0, err
	}
	feedbackPage := doc.PageNo()
	doc.AddBookmark(0, "Feedback and Approvals", feedbackPage, 20)
	if err := doc.SetFont(fontFamily, "B", 14); err != nil {
		return 0, err
	}
	doc.SetTextColor(navy)
	doc.Text(15, 32, "Feedback & Approvals")
	doc.SetFillColor(teal)
	doc.Rect(15, 35, 26, 1.1, pdfgen.PaintFill)
	if err := doc.SetFont(fontFamily, "", 9.5); err != nil {
		return 0, err
	}
	doc.SetTextColor(bodyColor)
	doc.SetXY(15, 41)
	doc.MultiCell(180, 5.2, "Complete the fields below to confirm review. The form fields are interactive AcroForm widgets with generated appearances; annotations and the embedded attachment accompany the signed-off copy.", pdfgen.MultiCellOptions{Align: pdfgen.AlignLeft})

	// Form card.
	doc.SetFillColor(lightFill)
	doc.SetDrawColor(blueGray)
	doc.SetLineWidth(0.3)
	doc.RoundedRect(15, 62, 180, 88, 2.5, "", pdfgen.PaintFillStroke)

	label := func(x, y float64, text string) {
		if err := doc.SetFont(fontFamily, "B", 8); err != nil {
			return
		}
		doc.SetTextColor(navy)
		doc.Text(x, y, text)
	}
	label(22, 71, "Full name")
	label(110, 71, "Email")
	label(22, 89, "Comments")
	label(22, 121, "Plan")
	label(110, 121, "Reporting cycle")
	label(31, 146, "Approved for distribution")

	fieldStyle := func(f pdfgen.FormField) pdfgen.FormField {
		f.BorderColor = pdfgen.RGB(150, 170, 190)
		f.BorderWidth = 0.25
		f.FillColor = pdfgen.White
		f.TextColor = bodyColor
		f.FontSize = 10
		return f
	}
	formFields := []pdfgen.FormField{
		{
			Name: "full_name", Type: pdfgen.FormFieldText, X: 22, Y: 75, Width: 80, Height: 10,
			Value: "Ada Lovelace", Required: true,
		},
		{
			Name: "email", Type: pdfgen.FormFieldText, X: 110, Y: 75, Width: 78, Height: 10,
			Value: "ada@northwind.example", Required: true,
		},
		{
			Name: "comments", Type: pdfgen.FormFieldText, X: 22, Y: 93, Width: 166, Height: 23,
			Value:     "Looks good overall. Please confirm the LATAM pipeline update before sign-off and share the final planning calendar with regional leads.",
			Multiline: true,
		},
		{
			Name: "reporting_cycle", Type: pdfgen.FormFieldDropdown, X: 110, Y: 126, Width: 78, Height: 10,
			Options: []string{"FY2026", "FY2027", "Both"}, Value: "FY2026",
		},
		{
			Name: "approved", Type: pdfgen.FormFieldCheckbox, X: 22, Y: 141, Width: 6, Height: 6,
			Checked: true, Required: true,
		},
	}
	planBase := pdfgen.FormField{Name: "plan", Type: pdfgen.FormFieldRadio, Y: 124, Width: 5, Height: 5}
	planOptions := []struct {
		option  string
		x       float64
		checked bool
	}{
		{"Basic", 22, false},
		{"Pro", 48, true},
		{"Enterprise", 74, false},
	}
	for _, option := range planOptions {
		plan := planBase
		plan.X = option.x
		plan.Option = option.option
		plan.Checked = option.checked
		formFields = append(formFields, plan)
	}
	for _, field := range formFields {
		if err := doc.AddFormField(fieldStyle(field)); err != nil {
			return 0, err
		}
	}
	if err := doc.SetFont(fontFamily, "", 8.5); err != nil {
		return 0, err
	}
	doc.SetTextColor(bodyColor)
	doc.Text(29, 128.5, "Basic")
	doc.Text(55, 128.5, "Pro")
	doc.Text(81, 128.5, "Enterprise")

	// Annotations panel.
	doc.SetFillColor(pdfgen.RGB(250, 248, 240))
	doc.SetDrawColor(pdfgen.RGB(232, 222, 196))
	doc.RoundedRect(15, 162, 180, 50, 2.5, "", pdfgen.PaintFillStroke)
	if err := doc.SetFont(fontFamily, "B", 8.5); err != nil {
		return 0, err
	}
	doc.SetTextColor(navy)
	doc.Text(22, 172, "ANNOTATIONS & DOCUMENT CONTROL")
	doc.SetDrawColor(pdfgen.RGB(225, 214, 186))
	doc.SetLineWidth(0.2)
	doc.Line(22, 175, 190, 175)

	if err := doc.SetFont(fontFamily, "", 9.5); err != nil {
		return 0, err
	}
	doc.SetTextColor(bodyColor)
	reviewLine := "Please review the LATAM pipeline note before final sign-off."
	doc.Text(22, 185, reviewLine)
	reviewWidth := doc.GetStringWidth(reviewLine)
	if err := doc.AddAnnotation(pdfgen.Annotation{
		Type: pdfgen.AnnotationHighlight, X: 21.3, Y: 180.3, Width: reviewWidth + 1.4, Height: 5.6,
		Contents: "Pending LATAM confirmation", Opacity: 0.45,
	}); err != nil {
		return 0, err
	}
	if err := doc.AddNote(185, 166, "Check LATAM conversion assumptions with finance before circulating."); err != nil {
		return 0, err
	}
	if err := doc.AddAnnotation(pdfgen.Annotation{
		Type: pdfgen.AnnotationStamp, X: 145, Y: 187, Width: 42, Height: 15,
		Icon: "Approved", Subject: "Strategy Office", Contents: "Approved for distribution",
	}); err != nil {
		return 0, err
	}
	if err := doc.SetFont(fontFamily, "", 8); err != nil {
		return 0, err
	}
	doc.SetTextColor(muted)
	doc.Text(22, 207, "Attachment: fy2026-review.csv  ·  Sticky note and highlight annotations are included in the PDF.")
	if err := doc.AddAttachment(pdfgen.Attachment{
		Name:        "fy2026-review.csv",
		Description: "Product performance extract",
		MIMEType:    "text/csv",
		Data:        []byte("product,units,revenue\nPlatform Enterprise,132,486000\nData Studio Pro,164,189500\n"),
	}); err != nil {
		return 0, err
	}

	// Small footer barcode/control code inside the final page content.
	if err := doc.SetFont(fontFamily, "", 8.5); err != nil {
		return 0, err
	}
	doc.SetTextColor(muted)
	doc.Text(22, 222, "Next review: 15 January 2027  ·  Owner: Strategy Office")
	if err := doc.SetFont(fontFamily, "B", 8.5); err != nil {
		return 0, err
	}
	doc.SetTextColor(navy)
	doc.Text(15, 242, "Document control")
	if err := doc.Code128(15, 246, "FORM-2026-APPR", pdfgen.BarcodeOptions{
		Width: 52, Height: 9, ShowText: true, FontFamily: fontFamily, FontSize: 7, Color: deepNavy,
	}); err != nil {
		return 0, err
	}

	if err := doc.OutputFileAndClose(path); err != nil {
		return 0, err
	}
	return doc.PageCount(), nil
}

func drawRightText(doc *pdfgen.Document, rightX, y float64, text string) {
	width := doc.GetStringWidth(text)
	doc.Text(rightX-width, y, text)
}

func drawNativeChart(doc *pdfgen.Document, fontFamily string, navy, deepNavy, teal, orange, muted, gridColor, blueGray pdfgen.Color) {
	// Chart card.
	doc.SetFillColor(pdfgen.RGB(248, 250, 252))
	doc.SetDrawColor(blueGray)
	doc.SetLineWidth(0.3)
	doc.RoundedRect(15, 58, 180, 66, 2.5, "", pdfgen.PaintFillStroke)

	left, right := 30.0, 188.0
	top, bottom := 72.0, 110.0
	plotW := right - left
	plotH := bottom - top
	for i := 0; i <= 4; i++ {
		y := bottom - float64(i)*plotH/4
		doc.SetDrawColor(gridColor)
		doc.SetLineWidth(0.2)
		doc.Line(left, y, right, y)
	}
	doc.SetDrawColor(pdfgen.RGB(150, 163, 178))
	doc.SetLineWidth(0.35)
	doc.Line(left, top, left, bottom)
	doc.Line(left, bottom, right, bottom)

	revenue := []float64{52, 64, 58, 78, 86, 95}
	costs := []float64{34, 40, 38, 46, 50, 55}
	groups := len(revenue)
	groupW := plotW / float64(groups)
	barW := 8.2
	gap := 1.6
	centers := make([]float64, groups)
	topPoints := make([]float64, groups)
	for i := 0; i < groups; i++ {
		center := left + groupW*(float64(i)+0.5)
		centers[i] = center
		xA := center - (barW*2+gap)/2
		xB := xA + barW + gap
		hA := revenue[i] / 100 * plotH
		hB := costs[i] / 100 * plotH
		yA := bottom - hA
		yB := bottom - hB
		topPoints[i] = yA
		if err := doc.GradientRect(xA, yA, barW, hA, pdfgen.Gradient{
			Kind: pdfgen.GradientLinear, X1: xA, Y1: yA, X2: xA, Y2: bottom,
			Stops: []pdfgen.GradientStop{
				{Offset: 0, Color: pdfgen.RGB(45, 108, 164)},
				{Offset: 1, Color: deepNavy},
			},
			Extend: true,
		}); err != nil {
			return
		}
		if err := doc.GradientRect(xB, yB, barW, hB, pdfgen.Gradient{
			Kind: pdfgen.GradientLinear, X1: xB, Y1: yB, X2: xB, Y2: bottom,
			Stops: []pdfgen.GradientStop{
				{Offset: 0, Color: pdfgen.RGB(79, 196, 178)},
				{Offset: 1, Color: teal},
			},
			Extend: true,
		}); err != nil {
			return
		}
		// Value label inside the primary bar.
		if err := doc.SetFont(fontFamily, "B", 7); err != nil {
			return
		}
		doc.SetTextColor(pdfgen.White)
		label := fmt.Sprintf("%.0f", revenue[i])
		doc.Text(center-(barW*2+gap)/2+barW/2-doc.GetStringWidth(label)/2, yA+4.4, label)
		// Quarter label under the group.
		if err := doc.SetFont(fontFamily, "", 7.5); err != nil {
			return
		}
		doc.SetTextColor(muted)
		q := fmt.Sprintf("Q%d", i+1)
		doc.Text(center-doc.GetStringWidth(q)/2, 118, q)
	}
	// Trend line through primary bars.
	doc.SetDrawColor(orange)
	doc.SetLineWidth(0.6)
	for i := 0; i < groups-1; i++ {
		doc.Line(centers[i], topPoints[i]-1.8, centers[i+1], topPoints[i+1]-1.8)
	}
	doc.SetFillColor(orange)
	for i := 0; i < groups; i++ {
		doc.Circle(centers[i], topPoints[i]-1.8, 0.9, pdfgen.PaintFill)
	}

	// Legend at the top right of the card.
	doc.SetFillColor(navy)
	doc.Rect(128, 62, 4, 3, pdfgen.PaintFill)
	if err := doc.SetFont(fontFamily, "", 7.5); err != nil {
		return
	}
	doc.SetTextColor(muted)
	doc.Text(133.5, 65, "Revenue")
	doc.SetFillColor(teal)
	doc.Rect(158, 62, 4, 3, pdfgen.PaintFill)
	doc.Text(163.5, 65, "Operating costs")
}

func drawInsightCards(doc *pdfgen.Document, fontFamily string, top float64, navy, teal, blueGray, muted, bodyColor, gridColor pdfgen.Color) {
	const cardHeight = 42.0
	if top+cardHeight > 277 {
		return
	}
	type card struct {
		title  string
		accent pdfgen.Color
		fill   pdfgen.Color
		items  []string
	}
	cards := []card{
		{
			title: "WHAT WENT WELL", accent: teal, fill: pdfgen.RGB(243, 250, 247),
			items: []string{"Enterprise expansion revenue +14%", "Support response time down 22%", "Gross margin improved 180 bps"},
		},
		{
			title: "WATCH LIST", accent: navy, fill: pdfgen.RGB(244, 248, 252),
			items: []string{"LATAM pipeline conversion pace", "Two enterprise renewals in Q1", "EMEA hiring ramp and onboarding"},
		},
	}
	for i, c := range cards {
		x := 15.0 + float64(i)*93.0
		doc.SetFillColor(c.fill)
		doc.SetDrawColor(blueGray)
		doc.SetLineWidth(0.3)
		doc.RoundedRect(x, top, 87, cardHeight, 2.5, "", pdfgen.PaintFillStroke)
		doc.SetFillColor(c.accent)
		doc.Rect(x+6, top+6, 2.2, 4, pdfgen.PaintFill)
		if err := doc.SetFont(fontFamily, "B", 8.5); err != nil {
			return
		}
		doc.SetTextColor(navy)
		doc.Text(x+11, top+10.2, c.title)
		doc.SetDrawColor(gridColor)
		doc.SetLineWidth(0.2)
		doc.Line(x+6, top+14, x+81, top+14)
		if err := doc.SetFont(fontFamily, "", 8.3); err != nil {
			return
		}
		doc.SetTextColor(bodyColor)
		for j, item := range c.items {
			by := top + 23.5 + float64(j)*6.5
			doc.SetFillColor(c.accent)
			doc.Circle(x+8.2, by-1.1, 0.85, pdfgen.PaintFill)
			doc.Text(x+12, by, item)
		}
	}
}
