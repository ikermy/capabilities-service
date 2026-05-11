package decoder

import (
	"strings"
	"testing"
	"time"

	"github.com/ikermy/capabilities-service/internal/domain"
)

// sampleRawCA — реалистичный AAMVA Raw Text калифорнийских прав (IIN 636026).
const sampleRawCA = "ANSI 636026080102DL00410279ZA03200015DL\n" +
	"DAQH71408696\n" +
	"DCSPULLEY\n" +
	"DDEN\n" +
	"DACMICHELLE\n" +
	"DDFN\n" +
	"DADNONE\n" +
	"DDGN\n" +
	"DCAD\n" +
	"DCBNONE\n" +
	"DCDNONE\n" +
	"DBD02272022\n" +
	"DBB07042000\n" +
	"DBA07042034\n" +
	"DBC2\n" +
	"DAU069 in\n" +
	"DAYBRO\n" +
	"DAG14143 W COTTONTAIL LN\n" +
	"DAISURPRISE\n" +
	"DAJAZ\n" +
	"DAK853870000\n" +
	"DCGUSA\n"

// sampleRawAZ — AAMVA Raw Text с IIN 636029 (Oregon/другой штат для negative test).
const sampleRawAZ = "ANSI 636029080102DL00410279\n" +
	"DAQD12345678\n" +
	"DCSJOHNSON\n" +
	"DACJOHN\n" +
	"DBB01011990\n"

// revisions — набор ревизий для тестирования DetectRevision.
var testRevisions = []domain.RevisionConfig{
	{
		Name:          "US_CA_08292017",
		State:         "CA",
		Country:       "US",
		Enabled:       true,
		EffectiveDate: time.Date(2017, 8, 29, 0, 0, 0, 0, time.UTC),
		Fields: []domain.FieldConfig{
			{Name: "documentNumber", Code: "DAQ"},
			{Name: "lastName", Code: "DCS"},
			{Name: "firstName", Code: "DAC"},
			{Name: "dateOfBirth", Code: "DBB"},
			{Name: "dateOfExpiry", Code: "DBA"},
			{Name: "address", Code: "DAG"},
			{Name: "city", Code: "DAI"},
			{Name: "state", Code: "DAJ"},
		},
	},
	{
		Name:          "US_CA_01012010",
		State:         "CA",
		Country:       "US",
		Enabled:       true,
		EffectiveDate: time.Date(2010, 1, 1, 0, 0, 0, 0, time.UTC),
		Fields: []domain.FieldConfig{
			{Name: "documentNumber", Code: "DAQ"},
		},
	},
	{
		Name:          "US_OR_01012018",
		State:         "OR",
		Country:       "US",
		Enabled:       true,
		EffectiveDate: time.Date(2018, 1, 1, 0, 0, 0, 0, time.UTC),
		Fields: []domain.FieldConfig{
			{Name: "documentNumber", Code: "DAQ"},
			{Name: "lastName", Code: "DCS"},
			{Name: "firstName", Code: "DAC"},
		},
	},
}

// ─── ParseFields ─────────────────────────────────────────────────────────────

func TestParseFields_AllKnownFields(t *testing.T) {
	fields := testRevisions[0].Fields
	result := ParseFields(sampleRawCA, fields)

	tests := []struct {
		field string
		want  string
	}{
		{"documentNumber", "H71408696"},
		{"lastName", "PULLEY"},
		{"firstName", "MICHELLE"},
		{"dateOfBirth", "07042000"},
		{"dateOfExpiry", "07042034"},
		{"address", "14143 W COTTONTAIL LN"},
		{"city", "SURPRISE"},
		{"state", "AZ"},
	}

	for _, tc := range tests {
		got, ok := result[tc.field]
		if !ok {
			t.Errorf("ParseFields: field %q not found in result", tc.field)
			continue
		}
		if got != tc.want {
			t.Errorf("ParseFields: field %q = %q, want %q", tc.field, got, tc.want)
		}
	}
}

func TestParseFields_EmptyFields(t *testing.T) {
	result := ParseFields(sampleRawCA, nil)
	if len(result) != 0 {
		t.Errorf("ParseFields: expected empty result for nil fields, got %d entries", len(result))
	}
}

func TestParseFields_UnknownCode(t *testing.T) {
	fields := []domain.FieldConfig{
		{Name: "nonExistent", Code: "ZZZ"},
	}
	result := ParseFields(sampleRawCA, fields)
	if _, ok := result["nonExistent"]; ok {
		t.Error("ParseFields: expected no result for unknown AAMVA code ZZZ")
	}
}

func TestParseFields_EmptyCode(t *testing.T) {
	fields := []domain.FieldConfig{
		{Name: "someField", Code: ""},
	}
	result := ParseFields(sampleRawCA, fields)
	if _, ok := result["someField"]; ok {
		t.Error("ParseFields: field with empty Code should be skipped")
	}
}

func TestParseFields_ServiceCharsStripped(t *testing.T) {
	// Строка с служебными символами RS/US перед кодом поля.
	raw := "ANSI 636026080102DL\n\x1eDACSARAH\nDCSCONNOR\n"
	fields := []domain.FieldConfig{
		{Name: "firstName", Code: "DAC"},
		{Name: "lastName", Code: "DCS"},
	}
	result := ParseFields(raw, fields)
	if result["firstName"] != "SARAH" {
		t.Errorf("ParseFields: firstName = %q, want SARAH", result["firstName"])
	}
	if result["lastName"] != "CONNOR" {
		t.Errorf("ParseFields: lastName = %q, want CONNOR", result["lastName"])
	}
}

// ─── DetectRevision ───────────────────────────────────────────────────────────

func TestDetectRevision_CaliforniaIIN636026(t *testing.T) {
	rev := DetectRevision(sampleRawCA, testRevisions)
	if rev == "" {
		t.Fatal("DetectRevision: expected to detect a revision for IIN 636026 (CA), got empty string")
	}
	if !strings.HasPrefix(rev, "US_CA_") {
		t.Errorf("DetectRevision: expected US_CA_* revision, got %q", rev)
	}
}

func TestDetectRevision_PicksMostRecent(t *testing.T) {
	// Два CA ревизии — должна выбраться более поздняя (2017 > 2010).
	rev := DetectRevision(sampleRawCA, testRevisions)
	if rev != "US_CA_08292017" {
		t.Errorf("DetectRevision: expected US_CA_08292017 (most recent), got %q", rev)
	}
}

func TestDetectRevision_OregonIIN636027(t *testing.T) {
	raw := "ANSI 636027080102DL\nDAQD12345678\nDCSWILLIAMS\nDACROBERT\n"
	rev := DetectRevision(raw, testRevisions)
	if rev != "US_OR_01012018" {
		t.Errorf("DetectRevision: expected US_OR_01012018 for IIN 636027, got %q", rev)
	}
}

func TestDetectRevision_UnknownIIN(t *testing.T) {
	raw := "ANSI 999999080102DL\nDAQTEST\n"
	rev := DetectRevision(raw, testRevisions)
	if rev != "" {
		t.Errorf("DetectRevision: expected empty string for unknown IIN, got %q", rev)
	}
}

func TestDetectRevision_NoANSIHeader(t *testing.T) {
	rev := DetectRevision("GARBAGE DATA", testRevisions)
	if rev != "" {
		t.Errorf("DetectRevision: expected empty string for non-AAMVA data, got %q", rev)
	}
}

func TestDetectRevision_OnlyDisabledRevisions(t *testing.T) {
	disabled := []domain.RevisionConfig{
		{Name: "US_CA_DISABLED", State: "CA", Country: "US", Enabled: false},
	}
	rev := DetectRevision(sampleRawCA, disabled)
	if rev != "" {
		t.Errorf("DetectRevision: expected empty for disabled revisions, got %q", rev)
	}
}

func TestDetectRevision_EmptyRevisions(t *testing.T) {
	rev := DetectRevision(sampleRawCA, nil)
	if rev != "" {
		t.Errorf("DetectRevision: expected empty for nil revisions, got %q", rev)
	}
}

