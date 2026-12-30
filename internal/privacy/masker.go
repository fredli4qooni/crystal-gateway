package privacy

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"unicode"

	pb "crystal-gateway/gen/creditriskpb"
)

type ApplicantPII struct {
	FullName      string `json:"full_name,omitempty"`
	NIK           string `json:"nik,omitempty"`
	AccountNumber string `json:"account_number,omitempty"`
}

type MaskedPII struct {
	FullNameMasked string `json:"full_name_masked"`
	NIKMasked      string `json:"nik_masked"`
	AccountMasked  string `json:"account_masked"`
}

func MaskApplicantPII(raw ApplicantPII) MaskedPII {
	return MaskedPII{
		FullNameMasked: MaskName(raw.FullName),
		NIKMasked:      MaskNIK(raw.NIK),
		AccountMasked:  MaskAccountNumber(raw.AccountNumber),
	}
}

func MaskName(input string) string {
	trimmed := strings.TrimSpace(input)
	if trimmed == "" {
		return ""
	}
	words := strings.Fields(trimmed)
	masked := make([]string, 0, len(words))
	for _, w := range words {
		runes := []rune(w)
		if len(runes) <= 1 {
			masked = append(masked, "*")
			continue
		}
		var b strings.Builder
		b.WriteRune(runes[0])
		for i := 1; i < len(runes); i++ {
			b.WriteRune('*')
		}
		masked = append(masked, b.String())
	}
	return strings.Join(masked, " ")
}

func onlyDigits(s string) string {
	var b strings.Builder
	for _, r := range s {
		if unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func MaskNIK(input string) string {
	digits := onlyDigits(input)
	if digits == "" {
		return ""
	}
	n := len(digits)
	if n < 8 {
		if n <= 2 {
			return strings.Repeat("*", n)
		}
		return strings.Repeat("*", n-2) + digits[n-2:]
	}
	return digits[:4] + strings.Repeat("*", n-8) + digits[n-4:]
}

func MaskAccountNumber(input string) string {
	digits := onlyDigits(input)
	if digits == "" {
		return ""
	}
	n := len(digits)
	if n <= 4 {
		return strings.Repeat("*", n)
	}
	return strings.Repeat("*", n-4) + digits[n-4:]
}

// FeatureHash computes a deterministic SHA-256 key strictly from non-PII model inputs.
func FeatureHash(modelVersion string, includeExplanation bool, f *pb.CreditFeatures) string {
	canonical := fmt.Sprintf(
		"%s|exp=%t|%.4f|%d|%d|%d|%d|%d|%d|%d|%d|%d|%d|%.4f|%.4f|%.4f|%.4f|%.4f|%.4f|%.4f|%.4f|%.4f|%.4f|%.4f|%.4f",
		modelVersion, includeExplanation,
		f.LimitBal, f.Sex, f.Education, f.Marriage, f.Age,
		f.Pay_0, f.Pay_2, f.Pay_3, f.Pay_4, f.Pay_5, f.Pay_6,
		f.BillAmt1, f.BillAmt2, f.BillAmt3, f.BillAmt4, f.BillAmt5, f.BillAmt6,
		f.PayAmt1, f.PayAmt2, f.PayAmt3, f.PayAmt4, f.PayAmt5, f.PayAmt6,
	)
	sum := sha256.Sum256([]byte(canonical))
	return hex.EncodeToString(sum[:])
}
