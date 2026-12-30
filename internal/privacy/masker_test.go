package privacy

import (
	"strings"
	"testing"

	pb "crystal-gateway/gen/creditriskpb"
)

func TestMaskApplicantPII(t *testing.T) {
	raw := ApplicantPII{
		FullName:      "Budi Santoso",
		NIK:           "3201123456788901",
		AccountNumber: "1234-5678-9012",
	}
	masked := MaskApplicantPII(raw)

	if masked.FullNameMasked != "B*** S******" {
		t.Fatalf("unexpected masked name: %q", masked.FullNameMasked)
	}
	if masked.NIKMasked != "3201********8901" {
		t.Fatalf("unexpected masked NIK: %q", masked.NIKMasked)
	}
	if masked.AccountMasked != "********9012" {
		t.Fatalf("unexpected masked account: %q", masked.AccountMasked)
	}

	// Ensure zero raw PII leaks
	joined := masked.FullNameMasked + " " + masked.NIKMasked + " " + masked.AccountMasked
	for _, secret := range []string{"Budi", "Santoso", "3201123456788901", "123456789012", "12345678"} {
		if strings.Contains(joined, secret) {
			t.Fatalf("raw PII leaked in masked output: %s", secret)
		}
	}
}

func TestMaskShortAndEmpty(t *testing.T) {
	if got := MaskName(""); got != "" {
		t.Fatalf("expected empty name, got %q", got)
	}
	if got := MaskNIK("123456"); got != "****56" {
		t.Fatalf("unexpected short NIK: %q", got)
	}
	if got := MaskAccountNumber("1234"); got != "****" {
		t.Fatalf("unexpected short account: %q", got)
	}
}

func TestFeatureHashDeterministic(t *testing.T) {
	f := &pb.CreditFeatures{
		LimitBal: 200000, Sex: 2, Education: 2, Marriage: 1, Age: 32,
		Pay_0: 1, BillAmt1: 50000, PayAmt1: 10000,
	}
	h1 := FeatureHash("mlp-v1.0.0", true, f)
	h2 := FeatureHash("mlp-v1.0.0", true, f)
	h3 := FeatureHash("lgbm-v1.0.0", true, f)
	if h1 != h2 {
		t.Fatalf("expected deterministic hash, got %s vs %s", h1, h2)
	}
	if h1 == h3 {
		t.Fatalf("expected different hash across model versions")
	}
	if len(h1) != 64 {
		t.Fatalf("expected sha256 hex len 64, got %d", len(h1))
	}
}
