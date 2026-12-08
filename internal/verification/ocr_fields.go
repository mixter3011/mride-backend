package verification

import (
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
)

func ocrLabel(labels string) *regexp.Regexp {
	return regexp.MustCompile(`(?i)^(?:` + labels + `)(?:[ \t]*[:=][ \t]*|[ \t]+)(.*)$`)
}

var (
	ocrName        = ocrLabel(`NAME OF (?:HOLDER|OWNER|INSURED|DRIVER)|(?:HOLDER|OWNER|INSURED|DRIVER|FULL) NAME|NAME`)
	ocrLicence     = ocrLabel(`(?:DRIVING )?LICEN[CS]E (?:NO\.?|NUMBER)|DL (?:NO\.?|NUMBER)`)
	ocrRC          = ocrLabel(`(?:REGISTRATION CERTIFICATE|RC) (?:NO\.?|NUMBER)`)
	ocrPolicy      = ocrLabel(`(?:INSURANCE )?POLICY (?:NO\.?|NUMBER)`)
	ocrPlate       = ocrLabel(`REGISTRATION (?:NO\.?|NUMBER)|VEHICLE (?:NO\.?|NUMBER)|PLATE(?: (?:NO\.?|NUMBER))?`)
	ocrExpiry      = ocrLabel(`(?:DATE OF )?EXPIRY(?: DATE)?|VALID (?:UP[ \t]*TO|UNTIL|TILL|TO)|VALIDITY(?: UP[ \t]*TO)?|EXPIRATION DATE`)
	ocrNumberValue = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 /-]{0,63}$`)
	ocrDigit       = regexp.MustCompile(`[0-9]`)
	ocrLetter      = regexp.MustCompile(`[A-Z]`)
)

func parseOCRFields(kind DocumentKind, text string) ocrResult {
	lines := strings.Split(text, "\n")
	result := ocrResult{
		Name:       ocrField(lines, ocrName, ocrNameValue),
		ExpiryDate: ocrField(lines, ocrExpiry, ocrDateValue),
	}
	switch kind {
	case DrivingLicence:
		result.Number = ocrField(lines, ocrLicence, ocrDocumentNumber)
	case Registration, Insurance:
		result.Plate = ocrField(lines, ocrPlate, ocrPlateValue)
		if kind == Registration {
			result.Number = ocrField(lines, ocrRC, ocrDocumentNumber)
			if result.Number == "" && !slices.ContainsFunc(lines, func(line string) bool {
				return ocrRC.MatchString(strings.TrimSpace(line))
			}) {
				result.Number = result.Plate
			}
		} else {
			result.Number = ocrField(lines, ocrPolicy, ocrDocumentNumber)
		}
	}
	return result
}

func ocrField(lines []string, label *regexp.Regexp, parse func(string) string) string {
	found := ""
	for _, line := range lines {
		parts := label.FindStringSubmatch(strings.TrimSpace(line))
		if len(parts) == 0 {
			continue
		}
		value := parse(strings.TrimSpace(parts[1]))
		if value == "" {
			continue
		}
		if found != "" && value != found {
			return "" // Conflicting fields require manual review.
		}
		found = value
	}
	return found
}

func ocrNameValue(value string) string {
	if strings.HasPrefix(strings.ToUpper(value), "OF ") {
		return ""
	}
	if value == "" || len(value) > 128 || strings.IndexFunc(value, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsMark(r) && !strings.ContainsRune(" .'-", r)
	}) >= 0 {
		return ""
	}
	if strings.IndexFunc(value, unicode.IsLetter) < 0 {
		return ""
	}
	return value
}

func ocrDocumentNumber(value string) string {
	if ocrNumberValue.MatchString(value) && ocrDigit.MatchString(value) {
		return value
	}
	return ""
}

func ocrPlateValue(value string) string {
	value = NormalizePlate(value)
	if len(value) > 20 || !ocrLetter.MatchString(value) || !ocrDigit.MatchString(value) {
		return ""
	}
	return value
}

func ocrDateValue(value string) string {
	value = strings.ReplaceAll(value, ".", "/")
	for _, layout := range []string{time.DateOnly, "2/1/2006", "2-1-2006"} {
		if parsed, err := time.Parse(layout, value); err == nil && parsed.Year() > 0 {
			return parsed.Format(time.DateOnly)
		}
	}
	return ""
}
