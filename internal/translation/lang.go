package translation

import "strings"

// iso639 maps ISO 639-2 (T and B) codes to ISO 639-1 for common languages.
var iso639 = map[string]string{
	"ara": "ar", "cat": "ca", "ces": "cs", "cze": "cs", "chi": "zh", "zho": "zh",
	"dan": "da", "deu": "de", "ger": "de", "dut": "nl", "nld": "nl", "ell": "el",
	"gre": "el", "eng": "en", "fin": "fi", "fra": "fr", "fre": "fr", "heb": "he",
	"hin": "hi", "hun": "hu", "ind": "id", "ita": "it", "jpn": "ja", "kor": "ko",
	"may": "ms", "msa": "ms", "nor": "no", "pol": "pl", "por": "pt", "ron": "ro",
	"rum": "ro", "rus": "ru", "spa": "es", "swe": "sv", "tha": "th", "tur": "tr",
	"ukr": "uk", "vie": "vi",
}

// parseLang splits a language tag ("eng", "pt-BR", "pt_br", "pob") into a
// lowercase base code (ISO 639-1 when known) and an uppercase region.
func parseLang(tag string) (base, region string) {
	tag = strings.ToLower(strings.ReplaceAll(strings.TrimSpace(tag), "_", "-"))
	if tag == "pob" {
		return "pt", "BR"
	}
	base, region, _ = strings.Cut(tag, "-")
	if short, ok := iso639[base]; ok {
		base = short
	}
	return base, strings.ToUpper(region)
}

// isPortuguese reports whether tag means Brazilian or unspecified Portuguese.
func isPortuguese(tag string) bool {
	base, region := parseLang(tag)
	return base == "pt" && (region == "" || region == "BR")
}

// sameLanguage reports whether tag is the wanted language, ignoring region.
// Undetermined tags never match.
func sameLanguage(tag, want string) bool {
	base, _ := parseLang(tag)
	wantBase, _ := parseLang(want)
	return base != "" && base != "und" && base == wantBase
}
