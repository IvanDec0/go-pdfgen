package pdfgen_test

import (
	"bytes"
	"fmt"

	pdfgen "github.com/IvanDec0/go-pdfgen/pdfgen"
)

func ExampleNew() {
	doc, err := pdfgen.New(
		pdfgen.WithCompression(false),
		pdfgen.WithDeterministicOutput(true),
	)
	if err != nil {
		panic(err)
	}
	if err := doc.SetFont("Helvetica", "", 12); err != nil {
		panic(err)
	}
	if err := doc.AddPage(); err != nil {
		panic(err)
	}
	doc.Text(20, 30, "Hello, PDF")

	data, err := doc.Bytes()
	if err != nil {
		panic(err)
	}
	fmt.Println(bytes.HasPrefix(data, []byte("%PDF-1.7")))
	fmt.Println(bytes.Contains(data, []byte("(Hello, PDF)")))
	// Output:
	// true
	// true
}

func ExampleDocument_Table() {
	doc, err := pdfgen.New(
		pdfgen.WithCompression(false),
		pdfgen.WithDeterministicOutput(true),
	)
	if err != nil {
		panic(err)
	}
	if err := doc.SetFont("Helvetica", "", 10); err != nil {
		panic(err)
	}
	err = doc.Table(
		[]string{"Item", "Qty"},
		[][]string{{"Apples", "3"}, {"Pears", "5"}},
		pdfgen.TableOptions{RepeatHeader: true},
	)
	if err != nil {
		panic(err)
	}
	data, err := doc.Bytes()
	if err != nil {
		panic(err)
	}
	fmt.Println(doc.PageCount(), bytes.Contains(data, []byte("(Apples)")), bytes.Contains(data, []byte("(Pears)")))
	// Output:
	// 1 true true
}

func ExampleDocument_Code128() {
	doc, err := pdfgen.New(
		pdfgen.WithCompression(false),
		pdfgen.WithDeterministicOutput(true),
	)
	if err != nil {
		panic(err)
	}
	err = doc.Code128(20, 20, "ORDER-42", pdfgen.BarcodeOptions{
		Height: 10, ShowText: true, FontFamily: "Helvetica",
	})
	if err != nil {
		panic(err)
	}
	data, err := doc.Bytes()
	if err != nil {
		panic(err)
	}
	fmt.Println(bytes.Contains(data, []byte(" re")), bytes.Contains(data, []byte("(ORDER-42)")))
	// Output:
	// true true
}

func ExampleWithEncryption() {
	doc, err := pdfgen.New(
		pdfgen.WithCompression(false),
		pdfgen.WithEncryption(pdfgen.EncryptionOptions{
			UserPassword:  "reader",
			OwnerPassword: "owner",
		}),
	)
	if err != nil {
		panic(err)
	}
	if err := doc.SetFont("Helvetica", "", 12); err != nil {
		panic(err)
	}
	doc.Text(20, 30, "Confidential text")

	data, err := doc.Bytes()
	if err != nil {
		panic(err)
	}
	fmt.Println(bytes.Contains(data, []byte("/Filter /Standard")))
	fmt.Println(bytes.Contains(data, []byte("Confidential")))
	// Output:
	// true
	// false
}
