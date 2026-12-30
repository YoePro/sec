package analysiscontracts

import "fmt"

// RecordStatus says what one record means for the selected program and plan.
type RecordStatus string

const (
	// Attests: the record belongs to a declaration of the program.
	Attests RecordStatus = "attests"
	// OtherTarget: the record is for another platform and does not apply.
	OtherTarget RecordStatus = "other target"
	// NotInProgram: no declaration that the program contains has the identity.
	NotInProgram RecordStatus = "not in the program"
	// ClaimsNothing: the declaration states no guarantee to attest to.
	ClaimsNothing RecordStatus = "claims nothing"
	// Stale: the declaration is not the one that the record attests to.
	Stale RecordStatus = "stale"
	// UndefinedOperation: the plan defines no such runtime or platform operation.
	UndefinedOperation RecordStatus = "undefined operation"
	// Ambiguous: another record covers some of the same implementations.
	Ambiguous RecordStatus = "ambiguous"
)

// RecordResult is the status of one record. Declaration names the declaration
// that has the record's identity, if any.
type RecordResult struct {
	Record      Record
	Status      RecordStatus
	Declaration string
}

// Validate compares each record with the declarations and operations that
// subjects gives for the record's library. A problem is a record that can never
// be evidence as it stands; a record for another platform or for a declaration
// that this program leaves out is not one. It reads metadata only and decides
// nothing about trust.
// Rules: rules/tooling/cli.md — § 11(3); rules/platform/ffi.md — §§ 57.5, 57.6.
func Validate(pkg *Package, os, arch, abi string, subjects func(library string) []Subject) ([]RecordResult, []Diagnostic) {
	results := make([]RecordResult, len(pkg.Records))
	var problems []Diagnostic
	for index, record := range pkg.Records {
		result := RecordResult{Record: record, Status: NotInProgram}
		reject := func(status RecordStatus, format string, args ...any) {
			result.Status = status
			problems = append(problems, Diagnostic{Message: fmt.Sprintf("contracts[%d]: ", index) + fmt.Sprintf(format, args...)})
		}
		if record.OS != os || record.Arch != arch || record.ABI != abi {
			result.Status = OtherTarget
		} else {
			if record.Kind != Foreign {
				result.Status = UndefinedOperation
			}
			for _, subject := range subjects(record.Library) {
				id, fingerprint := subject.Identity(pkg.ID)
				if subject.Kind != record.Kind || id != record.ID {
					continue
				}
				result.Declaration = subject.Name
				switch {
				case subject.Declaration != record.SourceBacked():
					reject(Stale, "%s", DeclarationIsAuthority)
				case record.SourceBacked() && record.ContractFingerprint != fingerprint:
					reject(Stale, "the record attests to another version of the declaration of %s; generate it again and check the evidence", subject.Name)
				case subject.Declaration && subject.Declared.Empty():
					result.Status = ClaimsNothing
				default:
					result.Status = Attests
				}
				break
			}
			if result.Status == UndefinedOperation {
				reject(UndefinedOperation, "the plan defines no %s operation with this identity", record.Kind)
			}
		}
		for earlier, other := range pkg.Records[:index] {
			if record.overlaps(other) {
				reject(Ambiguous, "it covers some of the same versions of %s as contracts[%d]; neither can be selected for them", record.Library, earlier)
				break
			}
		}
		results[index] = result
	}
	return results, problems
}

// overlaps reports whether two records can both match one implementation.
// Rules: rules/platform/ffi.md — § 57.6.
func (record Record) overlaps(other Record) bool {
	if record.Kind != other.Kind || record.ID != other.ID || record.Library != other.Library || record.OS != other.OS || record.Arch != other.Arch || record.ABI != other.ABI {
		return false
	}
	_, both := versionRange(append(append(record.LibraryVersions[:0:0], record.LibraryVersions...), other.LibraryVersions...))
	return both
}
