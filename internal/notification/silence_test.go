package notification

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"ops-platform/internal/resource"
)

func TestSilenceInputValidation(t *testing.T) {
	tenant := uuid.Must(uuid.NewV7())
	cluster := "cluster-uid-local"
	canonical := resource.CanonicalID{Domain: "k8s", Tenant: tenant.String(), Scope: cluster, APIGroup: "core", Kind: "Pod", StableID: "uid-1"}.String()
	foreign := resource.CanonicalID{Domain: "k8s", Tenant: uuid.Must(uuid.NewV7()).String(), Scope: cluster, APIGroup: "core", Kind: "Pod", StableID: "uid-1"}.String()
	window := func() SilenceInput {
		return SilenceInput{Name: "维护窗口", ClusterUID: cluster, StartsAt: time.Now().UTC(), EndsAt: time.Now().UTC().Add(time.Hour), Reason: "计划内维护"}
	}
	if err := window().validate(tenant); err != nil {
		t.Fatalf("valid silence rejected: %v", err)
	}
	cases := map[string]func(*SilenceInput){
		"empty name":      func(s *SilenceInput) { s.Name = "" },
		"padded name":     func(s *SilenceInput) { s.Name = " 维护窗口 " },
		"long name":       func(s *SilenceInput) { s.Name = strings.Repeat("长", 129) },
		"empty cluster":   func(s *SilenceInput) { s.ClusterUID = "" },
		"padded cluster":  func(s *SilenceInput) { s.ClusterUID = " cluster " },
		"padded ns":       func(s *SilenceInput) { s.Namespace = " apps " },
		"long ns":         func(s *SilenceInput) { s.Namespace = strings.Repeat("n", 254) },
		"window inverted": func(s *SilenceInput) { s.StartsAt, s.EndsAt = s.EndsAt, s.StartsAt },
		"zero start":      func(s *SilenceInput) { s.StartsAt = time.Time{} },
		"empty reason":    func(s *SilenceInput) { s.Reason = "" },
		"padded reason":   func(s *SilenceInput) { s.Reason = " 原因 " },
		"long reason":     func(s *SilenceInput) { s.Reason = strings.Repeat("因", 513) },
		"foreign canonical": func(s *SilenceInput) {
			s.ResourceCanonicalID = foreign
		},
		"unparsable canonical": func(s *SilenceInput) {
			s.ResourceCanonicalID = "not-a-canonical-id"
		},
	}
	for name, mutate := range cases {
		input := window()
		mutate(&input)
		if err := input.validate(tenant); err == nil {
			t.Fatalf("%s: invalid silence accepted", name)
		}
	}
	canonicalScoped := window()
	canonicalScoped.ResourceCanonicalID = canonical
	if err := canonicalScoped.validate(tenant); err != nil {
		t.Fatalf("own-cluster canonical rejected: %v", err)
	}
	if err := (SilenceInput{}).validate(uuid.Nil); err == nil {
		t.Fatal("empty silence accepted")
	}
}

func TestRuleLinkInputValidation(t *testing.T) {
	tenant := uuid.Must(uuid.NewV7())
	cluster := "cluster-uid-local"
	valid := RuleLinkInput{Name: "噪音规则", MatchMode: "rule_id", RuleIdentity: "KubePodCrashLooping", ClusterUID: cluster}
	if err := valid.validate(tenant); err != nil {
		t.Fatalf("valid rule link rejected: %v", err)
	}
	family := valid
	family.MatchMode = "rule_family"
	family.RuleIdentity = "kubernetes-system"
	if err := family.validate(tenant); err != nil {
		t.Fatalf("family mode rejected: %v", err)
	}
	for name, mutate := range map[string]func(*RuleLinkInput){
		"unknown mode":     func(l *RuleLinkInput) { l.MatchMode = "regex" },
		"empty identity":   func(l *RuleLinkInput) { l.RuleIdentity = "" },
		"control identity": func(l *RuleLinkInput) { l.RuleIdentity = "rule\ninjected" },
		"padded identity":  func(l *RuleLinkInput) { l.RuleIdentity = " rule " },
		"empty cluster":    func(l *RuleLinkInput) { l.ClusterUID = "" },
		"empty name":       func(l *RuleLinkInput) { l.Name = "" },
	} {
		link := valid
		mutate(&link)
		if err := link.validate(tenant); err == nil {
			t.Fatalf("%s: invalid rule link accepted", name)
		}
	}
}

func TestBlockingRuleErrorCarriesReference(t *testing.T) {
	err := &ErrSilenced{Reference: "silence/维护窗口"}
	var silenced *ErrSilenced
	if !errors.As(err, &silenced) || silenced.Reference != "silence/维护窗口" {
		t.Fatal("ErrSilenced must stay addressable through errors.As")
	}
	if !strings.Contains(err.Error(), "维护窗口") {
		t.Fatal("the denial must name the deciding rule")
	}
}
