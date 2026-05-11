package decoder

import (
	"strings"

	"github.com/ikermy/capabilities-service/internal/domain"
)

// jurisdictionMap — маппинг AAMVA Issuer Identification Number (IIN) на код штата/провинции.
// Источник: AAMVA DL/ID Card Design Standard (Annex D).
var jurisdictionMap = map[string]string{
	// USA
	"636000": "VA", // Virginia
	"636001": "NY",
	"636002": "MA",
	"636003": "MD",
	"636004": "NC",
	"636005": "SC",
	"636006": "CT",
	"636007": "LA",
	"636008": "MS",
	"636009": "TX",
	"636010": "CA",
	"636011": "FL",
	"636012": "OH",
	"636013": "MI",
	"636014": "IL",
	"636015": "PA",
	"636016": "NJ",
	"636017": "GA",
	"636018": "TN",
	"636019": "IN",
	"636020": "MO",
	"636021": "WI",
	"636022": "MN",
	"636023": "CO",
	"636024": "AL",
	"636025": "KY",
	"636026": "CA", // California (older IIN)
	"636027": "OR",
	"636028": "WA",
	"636029": "AZ",
	"636030": "NV",
	"636031": "UT",
	"636032": "NM",
	"636033": "AR",
	"636034": "KS",
	"636035": "NE",
	"636036": "IA",
	"636037": "SD",
	"636038": "ND",
	"636039": "MT",
	"636040": "WY",
	"636041": "ID",
	"636042": "AK",
	"636043": "HI",
	"636044": "ME",
	"636045": "NH",
	"636046": "VT",
	"636047": "RI",
	"636048": "DE",
	"636049": "DC",
	"636050": "OK",
	"636051": "WV",
	"636052": "MS",
	"636053": "TX",
	"636054": "TX",
	"636055": "TX",
	// Canada
	"604426": "BC",
	"604427": "AB",
	"604428": "SK",
	"604429": "MB",
	"604430": "ON",
	"604431": "QC",
	"604432": "NB",
	"604433": "NS",
	"604434": "PE",
	"604435": "NL",
}

// ParseFields извлекает поля из нормализованного AAMVA Raw Text по конфигурации ревизии.
// Формат поля AAMVA: "DAC{value}\n" — код (3 символа) + значение до конца строки.
func ParseFields(normalizedRaw string, fields []domain.FieldConfig) map[string]string {
	result := make(map[string]string, len(fields))

	// Разбиваем на строки для точного поиска полей.
	lines := strings.Split(normalizedRaw, "\n")

	for _, field := range fields {
		code := field.Code
		if code == "" {
			continue
		}
		// Ищем строку, начинающуюся с кода поля.
		for _, line := range lines {
			// Убираем служебные AAMVA символы в начале строки (RS=0x1E, US=0x1F, GS=0x1D).
			trimmed := strings.TrimLeft(line, "\x1e\x1f\x1d ")
			if strings.HasPrefix(trimmed, code) && len(trimmed) > len(code) {
				value := strings.TrimSpace(trimmed[len(code):])
				if value != "" {
					result[field.Name] = value
				}
				break
			}
		}
	}

	return result
}

// DetectRevision определяет ревизию по ANSI-заголовку нормализованного Raw Text.
// Заголовок: ANSI {IIN:6}{AAMVA_Version:2}{JurisdictionVersion:2}{NumberOfEntries:2}...
// Возвращает имя ревизии из revisions или "" если не найдено.
func DetectRevision(normalizedRaw string, revisions []domain.RevisionConfig) string {
	// Нормализованный текст начинается с "ANSI " или "ANSI6...".
	ansiIdx := strings.Index(normalizedRaw, "ANSI")
	if ansiIdx == -1 {
		return ""
	}

	header := normalizedRaw[ansiIdx:]

	// Пропускаем "ANSI " (5 символов) и извлекаем IIN (6 символов).
	var iin string
	if strings.HasPrefix(header, "ANSI ") && len(header) >= 11 {
		iin = header[5:11]
	} else if strings.HasPrefix(header, "ANSI") && len(header) >= 10 {
		iin = header[4:10]
	} else {
		return ""
	}

	// Определяем код штата/провинции по IIN.
	stateCode, ok := jurisdictionMap[iin]
	if !ok {
		return ""
	}

	// Пробуем найти ревизию по State и Country.
	// Берём самую актуальную (последнюю по дате) для этого штата.
	var best *domain.RevisionConfig
	for i := range revisions {
		r := &revisions[i]
		if !r.Enabled {
			continue
		}
		if r.State == stateCode {
			if best == nil || r.EffectiveDate.After(best.EffectiveDate) {
				best = r
			}
		}
	}

	if best != nil {
		return best.Name
	}
	return ""
}

