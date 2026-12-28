package pdfsign

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/IvanDec0/go-pdfgen/internal/pdfcore"
	"github.com/IvanDec0/go-pdfgen/pdfgen"
)

func makeInternalSimplePDF(tb testing.TB) []byte {
	tb.Helper()
	gen, err := pdfgen.New(
		pdfgen.WithUnit(pdfgen.UnitPoint),
		pdfgen.WithDeterministicOutput(true),
	)
	if err != nil {
		tb.Fatal(err)
	}
	if err := gen.SetFont("Helvetica", "", 12); err != nil {
		tb.Fatal(err)
	}
	if err := gen.AddPage(); err != nil {
		tb.Fatal(err)
	}
	gen.Text(50, 100, "Internal multiple signatures fixture")
	data, err := gen.Bytes()
	if err != nil {
		tb.Fatal(err)
	}
	return data
}

func lastStartXref(t *testing.T, data []byte) int {
	t.Helper()
	idx := bytes.LastIndex(data, []byte("startxref"))
	if idx < 0 {
		t.Fatal("missing startxref")
	}
	rest := strings.TrimSpace(string(data[idx+len("startxref"):]))
	line := strings.SplitN(rest, "\n", 2)[0]
	line = strings.TrimSpace(line)
	value, err := strconv.Atoi(line)
	if err != nil {
		t.Fatalf("startxref value: %v", err)
	}
	return value
}

func TestVerifyMultipleSignatureFields(t *testing.T) {
	key, cert := testSigningIdentity(t)
	base := makeInternalSimplePDF(t)
	signed, _, err := Sign(base, SignOptions{
		Signer:      key,
		Certificate: cert,
		SigningTime: time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC),
		FieldName:   "FirstSig",
	})
	if err != nil {
		t.Fatalf("Sign: %v", err)
	}
	file, err := pdfcore.Open(signed, pdfcore.OpenOptions{})
	if err != nil {
		t.Fatalf("pdfcore.Open: %v", err)
	}
	rootRef, ok := file.Trailer()["Root"].(pdfcore.Ref)
	if !ok {
		t.Fatal("missing Root ref")
	}
	catalog, err := file.Catalog()
	if err != nil {
		t.Fatal(err)
	}
	acroRef, ok := catalog["AcroForm"].(pdfcore.Ref)
	if !ok {
		t.Fatal("missing AcroForm ref")
	}
	acroObj, err := file.Resolve(acroRef)
	if err != nil {
		t.Fatal(err)
	}
	acro, ok := acroObj.(pdfcore.Dict)
	if !ok {
		t.Fatal("AcroForm is not a dict")
	}
	fieldsObj, ok := acro.Get("Fields")
	if !ok {
		t.Fatal("missing Fields")
	}
	fieldsResolved, err := file.Resolve(fieldsObj)
	if err != nil {
		t.Fatal(err)
	}
	fields, ok := fieldsResolved.(pdfcore.Array)
	if !ok || len(fields) != 1 {
		t.Fatalf("Fields = %#v", fieldsResolved)
	}
	fieldRef, ok := fields[0].(pdfcore.Ref)
	if !ok {
		t.Fatal("field is not a ref")
	}
	fieldObj, err := file.GetObject(fieldRef.Num)
	if err != nil {
		t.Fatal(err)
	}
	fieldDict, ok := fieldObj.(pdfcore.Dict)
	if !ok {
		t.Fatal("field is not a dict")
	}
	sigRef, ok := fieldDict["V"].(pdfcore.Ref)
	if !ok {
		t.Fatal("V is not a ref")
	}
	sizeVal, _ := file.Trailer().IntValue("Size")
	nextNum := int(sizeVal)
	newFieldRef := pdfcore.Ref{Num: nextNum}
	newField := pdfcore.Dict{
		"FT": pdfcore.Name("Sig"),
		"T":  pdfcore.EncodeTextString("SecondSig"),
		"V":  sigRef,
	}
	newFields := make(pdfcore.Array, 0, len(fields)+1)
	newFields = append(newFields, fields...)
	newFields = append(newFields, newFieldRef)
	newAcro := acro.Clone()
	newAcro["Fields"] = newFields
	acroBytes, err := pdfcore.ObjectBytes(newAcro)
	if err != nil {
		t.Fatal(err)
	}
	fieldBytes, err := pdfcore.ObjectBytes(newField)
	if err != nil {
		t.Fatal(err)
	}
	oldXref := lastStartXref(t, signed)
	var out bytes.Buffer
	out.Write(signed)
	if len(signed) > 0 && signed[len(signed)-1] != '\n' {
		out.WriteByte('\n')
	}
	acroOffset := out.Len()
	fmt.Fprintf(&out, "%d 0 obj\n", acroRef.Num)
	out.Write(acroBytes)
	out.WriteString("\nendobj\n")
	fieldOffset := out.Len()
	fmt.Fprintf(&out, "%d 0 obj\n", nextNum)
	out.Write(fieldBytes)
	out.WriteString("\nendobj\n")
	xrefOffset := out.Len()
	out.WriteString("xref\n")
	fmt.Fprintf(&out, "%d 1\n%010d 00000 n \n", acroRef.Num, acroOffset)
	fmt.Fprintf(&out, "%d 1\n%010d 00000 n \n", nextNum, fieldOffset)
	out.WriteString("trailer\n")
	fmt.Fprintf(&out, "<< /Size %d /Root %d %d R /Prev %d >>\n", nextNum+1, rootRef.Num, rootRef.Gen, oldXref)
	out.WriteString("startxref\n")
	fmt.Fprintf(&out, "%d\n%%%%EOF\n", xrefOffset)
	updated := out.Bytes()

	reports, err := Verify(updated, VerifyOptions{})
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if len(reports) != 2 {
		t.Fatalf("got %d reports, want 2: %+v", len(reports), reports)
	}
	names := []string{reports[0].FieldName, reports[1].FieldName}
	if names[0] != "FirstSig" || names[1] != "SecondSig" {
		t.Fatalf("field names = %v", names)
	}
	delta := len(updated) - len(signed)
	for i, report := range reports {
		if report.Error != "" || !report.SignatureValid || !report.DigestValid || !report.SignedAttributesValid {
			t.Fatalf("report[%d] = %+v", i, report)
		}
		if report.CoversWholeDocument || report.TrailingChanges != delta {
			t.Fatalf("report[%d] coverage = %+v (delta %d)", i, report, delta)
		}
		if !hasWarning(report.Warnings, WarningTrailingChanges) {
			t.Fatalf("report[%d] missing trailing warning: %+v", i, report.Warnings)
		}
	}
}
