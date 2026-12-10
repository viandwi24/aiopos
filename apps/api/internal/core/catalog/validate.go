package catalog

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"pos/api/internal/core/catalog/api"
	"pos/api/internal/platform/apperr"
	"pos/api/internal/platform/money"
)

// fieldErr is a 422 pointing at one field.
func fieldErr(field, code, msg string) error {
	return apperr.ErrValidation.WithField(field, code, msg)
}

// text trims a person-typed value and checks it is not empty, not too long and has no control
// characters (they break receipts and CSV exports).
func text(field, v string, max int, required bool) (string, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		if required {
			return "", fieldErr(field, "required", "Wajib diisi.")
		}
		return "", nil
	}
	if utf8.RuneCountInString(v) > max {
		return "", fieldErr(field, "too_long", "Terlalu panjang.")
	}
	for _, r := range v {
		if unicode.IsControl(r) {
			return "", fieldErr(field, "invalid", "Berisi karakter yang tidak boleh.")
		}
	}
	return v, nil
}

func price(field string, p money.IDR) error {
	if p < 0 || p > api.MaxPrice {
		return fieldErr(field, "out_of_range", "Di luar batas yang wajar.")
	}
	return nil
}

func optPrice(field string, p *money.IDR) error {
	if p == nil {
		return nil
	}
	return price(field, *p)
}

func kind(k string) (string, error) {
	switch k {
	case api.KindItem, api.KindService:
		return k, nil
	}
	return "", fieldErr("kind", "invalid", "Pilih item atau service.")
}

// likePattern escapes the LIKE wildcards of a search term (the query uses escape '\').
func likePattern(q string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(q)
}
