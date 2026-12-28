package pdfdoc

import "github.com/IvanDec0/go-pdfgen/internal/pdfcore"

// RepairWarningCode identifies the category of a repair warning.
type RepairWarningCode = pdfcore.RepairWarningCode

// Repair warning codes.
const (
	RepairWarningStartXRef      = pdfcore.RepairWarningStartXRef
	RepairWarningXRef           = pdfcore.RepairWarningXRef
	RepairWarningTrailer        = pdfcore.RepairWarningTrailer
	RepairWarningCatalog        = pdfcore.RepairWarningCatalog
	RepairWarningPageTree       = pdfcore.RepairWarningPageTree
	RepairWarningStreamLength   = pdfcore.RepairWarningStreamLength
	RepairWarningSkippedObjects = pdfcore.RepairWarningSkippedObjects
	RepairWarningScanLimit      = pdfcore.RepairWarningScanLimit
)

// RepairWarning is a recoverable problem encountered while repairing a PDF.
type RepairWarning = pdfcore.RepairWarning

// RepairReport summarizes a repair pass over a damaged PDF.
type RepairReport = pdfcore.RepairReport

var (
	// ErrRepairNoPages reports that repair recovered zero pages.
	ErrRepairNoPages = pdfcore.ErrRepairNoPages
	// ErrRepairEncrypted reports that an encrypted document cannot be repaired
	// because the trailer ID needed for decryption is missing.
	ErrRepairEncrypted = pdfcore.ErrRepairEncrypted
)

// RepairReport returns the recovery outcome for this document. It reports
// Repaired=false for clean opens; look at it after opening with Repair=true
// (pdfedit.WithRepair(true)).
func (d *Document) RepairReport() RepairReport {
	if d == nil || d.file == nil {
		return RepairReport{}
	}
	return d.file.RepairReport()
}
