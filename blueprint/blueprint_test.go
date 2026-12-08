package blueprint

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, root, name, text string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func fixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	write(t, root, "blueprint/routes.yaml", "- id: R1\n  title: Polyhedra\n  weight: 0.25\n  idea: i\n  obstruction: o\n  known: k\n  first: f\n")
	write(t, root, "blueprint/nodes/SG00000001.yaml", "tag: SG00000001\nkind: definition\ntitle: Regular\nstatement: A regular scheme.\ntier: S\nlean:\n  statement: Singularity.IsRegularScheme\n")
	write(t, root, "blueprint/nodes/SG00000002.yaml", "tag: SG00000002\nkind: theorem\ntitle: Dimension 0\nstatement: Dim 0.\ntier: S\nuses: [SG00000001]\nlean:\n  statement: Singularity.ResolutionInDim\n  proof: Singularity.resolutionInDim_zero\nsources:\n  - paper: Hir64\n")
	write(t, root, "blueprint/nodes/SG00000003.yaml", "tag: SG00000003\nkind: theorem\ntitle: Dimension 1\nstatement: Dim 1.\ntier: T5\nuses: [SG00000004]\nroute: [R1]\nlean:\n  statement: Singularity.ResolutionInDim\n  proof: Singularity.resolutionInDim_one\n")
	write(t, root, "blueprint/nodes/SG00000004.yaml", "tag: SG00000004\nkind: hypothesis\ntitle: Normalization\nstatement: Finite.\ntier: T1\nlean:\n  statement: Singularity.Normalization\n")
	write(t, root, "blueprint/nodes/SG00000005.yaml", "tag: SG00000005\nkind: conjecture\ntitle: Dimension 4\nstatement: Open.\ntier: S\nlean:\n  statement: Singularity.ResolutionDimFourCharP\n")
	write(t, root, "papers/Hir64.yaml", "key: Hir64\ntitle: Resolution of singularities\ntag: P\ntier: T8\nwhy: char 0\nuse: [read]\n")
	write(t, root, "records/lean.json", `{"commit":"abc","decls":{
"Singularity.IsRegularScheme":{"kind":"def","axioms":["propext"]},
"Singularity.ResolutionInDim":{"kind":"def","axioms":[]},
"Singularity.resolutionInDim_zero":{"kind":"theorem","axioms":["propext","Classical.choice","Quot.sound"]},
"Singularity.resolutionInDim_one":{"kind":"theorem","axioms":["propext"]},
"Singularity.Normalization":{"kind":"def","axioms":[]},
"Singularity.ResolutionDimFourCharP":{"kind":"def","axioms":[]}}}`)
	return root
}

func TestLoadAndStatus(t *testing.T) {
	p, err := Load(fixture(t))
	if err != nil {
		t.Fatal(err)
	}
	if probs := p.Check(); len(probs) != 0 {
		t.Fatalf("problems: %v", probs)
	}
	want := map[string]string{
		"SG00000001": Defined,
		"SG00000002": Proved,
		"SG00000003": ProvedMod,
		"SG00000004": Stated,
		"SG00000005": Open,
	}
	for tag, st := range want {
		if got := p.Node(tag).Status; got != st {
			t.Errorf("%s: status %s, want %s (%s)", tag, got, st, p.Node(tag).Why)
		}
	}
	if got := p.Paper("Hir64").Nodes; len(got) != 1 || got[0] != "SG00000002" {
		t.Errorf("Hir64 nodes = %v", got)
	}
	if got := p.Node("SG00000001").UsedBy; len(got) != 1 {
		t.Errorf("used by = %v", got)
	}
}

func TestSorryIsNotAProof(t *testing.T) {
	root := fixture(t)
	write(t, root, "records/lean.json", `{"decls":{
"Singularity.IsRegularScheme":{"kind":"def","axioms":[]},
"Singularity.ResolutionInDim":{"kind":"def","axioms":[]},
"Singularity.resolutionInDim_zero":{"kind":"theorem","axioms":["sorryAx"]},
"Singularity.resolutionInDim_one":{"kind":"theorem","axioms":["propext","Singularity.myAxiom"]},
"Singularity.Normalization":{"kind":"def","axioms":[]},
"Singularity.ResolutionDimFourCharP":{"kind":"def","axioms":[]}}}`)
	p, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if got := p.Node("SG00000002").Status; got != Stated {
		t.Errorf("a proof with sorry has status %s", got)
	}
	if got := p.Node("SG00000003").Status; got != Stated {
		t.Errorf("a proof with a new axiom has status %s", got)
	}
}

func TestCheckFindsFaults(t *testing.T) {
	root := fixture(t)
	write(t, root, "blueprint/nodes/SG00000006.yaml", "tag: SG00000006\nkind: guess\ntitle: Bad\nstatement: x\ntier: T9\nuses: [SG00000007, SG00000006]\nsources:\n  - paper: Nobody\nroute: [R7]\n")
	write(t, root, "blueprint/nodes/SGbad.yaml", "tag: SGbad\nkind: lemma\ntitle: t\nstatement: s\ntier: T1\n")
	p, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	probs := strings.Join(p.Check(), "\n")
	for _, want := range []string{"kind \"guess\"", "tier \"T9\"", "SG00000007, which is not a node", "Nobody", "route \"R7\"", "cycle", "SGbad"} {
		if !strings.Contains(probs, want) {
			t.Errorf("the check does not report %q:\n%s", want, probs)
		}
	}
}

func TestUnknownFieldIsAnError(t *testing.T) {
	root := fixture(t)
	write(t, root, "papers/Bad.yaml", "key: Bad\ntitle: t\ntag: P\ntier: T1\nwhy: w\nstatus: proved\n")
	if _, err := Load(root); err == nil {
		t.Fatal("a paper record with an unknown field loads with no error")
	}
}

func TestPlannedNameIsNotAFault(t *testing.T) {
	root := fixture(t)
	write(t, root, "blueprint/nodes/SG00000006.yaml", "tag: SG00000006\nkind: theorem\ntitle: Dimension 2\nstatement: Dim 2.\ntier: T5\nlean:\n  statement: Singularity.ResolutionInDim\n  proof: Singularity.resolutionInDim_two\n")
	write(t, root, "blueprint/nodes/SG00000007.yaml", "tag: SG00000007\nkind: lemma\ntitle: Open locus\nstatement: Open.\ntier: T1\nlean:\n  statement: Singularity.regularLocus_isOpen\n")
	write(t, root, "papers/Lip78.yaml", "key: Lip78\ntitle: Desingularization of two-dimensional schemes\ntag: P\ntier: T5\nwhy: surfaces\nuse: [reuse, bridge]\n")
	p, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if probs := p.Check(); len(probs) != 0 {
		t.Fatalf("problems: %v", probs)
	}
	if got := p.Node("SG00000006").Status; got != Stated {
		t.Errorf("a statement with no proof in the records has status %s", got)
	}
	if got := p.Node("SG00000007").Status; got != Planned {
		t.Errorf("a name that is not in the records has status %s", got)
	}
}

func TestPartsStatus(t *testing.T) {
	root := fixture(t)
	write(t, root, "blueprint/nodes/SG00000006.yaml", "tag: SG00000006\nkind: lemma\ntitle: Charts\nstatement: Two parts.\ntier: T6\nlean:\n  parts:\n    - part: (a)\n      proof: Singularity.part_a\n    - part: (b)\n      proof: Singularity.part_b\n")
	write(t, root, "blueprint/nodes/SG00000007.yaml", "tag: SG00000007\nkind: lemma\ntitle: Half\nstatement: Two parts.\ntier: T6\nlean:\n  parts:\n    - part: (a)\n      proof: Singularity.part_a\n    - part: (b)\n      proof: Singularity.part_missing\n")
	write(t, root, "blueprint/nodes/SG00000008.yaml", "tag: SG00000008\nkind: lemma\ntitle: Sorry\nstatement: Two parts.\ntier: T6\nlean:\n  parts:\n    - part: (a)\n      proof: Singularity.part_a\n    - part: (b)\n      proof: Singularity.part_sorry\n")
	write(t, root, "blueprint/nodes/SG00000009.yaml", "tag: SG00000009\nkind: lemma\ntitle: Assumed\nstatement: Two parts.\ntier: T6\nhypotheses: [SG00000004]\nlean:\n  parts:\n    - part: (a)\n      proof: Singularity.part_a\n")
	write(t, root, "records/lean.json", `{"decls":{
"Singularity.IsRegularScheme":{"kind":"def","axioms":[]},
"Singularity.ResolutionInDim":{"kind":"def","axioms":[]},
"Singularity.resolutionInDim_zero":{"kind":"theorem","axioms":["propext"]},
"Singularity.resolutionInDim_one":{"kind":"theorem","axioms":["propext"]},
"Singularity.Normalization":{"kind":"def","axioms":[]},
"Singularity.ResolutionDimFourCharP":{"kind":"def","axioms":[]},
"Singularity.part_a":{"kind":"theorem","axioms":["propext","Quot.sound"]},
"Singularity.part_b":{"kind":"theorem","axioms":["Classical.choice"]},
"Singularity.part_sorry":{"kind":"theorem","axioms":["sorryAx"]}}}`)
	p, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if probs := p.Check(); len(probs) != 0 {
		t.Fatalf("problems: %v", probs)
	}
	want := map[string]string{"SG00000006": Proved, "SG00000007": Planned, "SG00000008": Stated, "SG00000009": ProvedMod}
	for tag, st := range want {
		if got := p.Node(tag).Status; got != st {
			t.Errorf("%s: status %s, want %s (%s)", tag, got, st, p.Node(tag).Why)
		}
	}
	if why := p.Node("SG00000007").Why; !strings.Contains(why, "part (b)") {
		t.Errorf("the reason does not name the missing part: %s", why)
	}
}

func TestPartsCheck(t *testing.T) {
	root := fixture(t)
	write(t, root, "blueprint/nodes/SG00000006.yaml", "tag: SG00000006\nkind: lemma\ntitle: Both\nstatement: s\ntier: T6\nlean:\n  statement: Singularity.ResolutionInDim\n  parts:\n    - part: (a)\n      proof: Singularity.part_a\n")
	write(t, root, "blueprint/nodes/SG00000007.yaml", "tag: SG00000007\nkind: lemma\ntitle: No label\nstatement: s\ntier: T6\nlean:\n  parts:\n    - proof: Singularity.part_a\n")
	p, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	probs := strings.Join(p.Check(), "\n")
	for _, want := range []string{"both a statement and parts", "needs a label"} {
		if !strings.Contains(probs, want) {
			t.Errorf("the check does not report %q:\n%s", want, probs)
		}
	}
}

// mathlibFixture adds a record of Mathlib and nodes that cite it.
func mathlibFixture(t *testing.T, version string) string {
	t.Helper()
	root := fixture(t)
	write(t, root, "records/lean.json", `{"commit":"abc","mathlib":"v4.35.0","decls":{
"Singularity.IsRegularScheme":{"kind":"def","axioms":["propext"]},
"Singularity.ResolutionInDim":{"kind":"def","axioms":[]},
"Singularity.resolutionInDim_zero":{"kind":"theorem","axioms":["propext","Classical.choice","Quot.sound"]},
"Singularity.resolutionInDim_one":{"kind":"theorem","axioms":["propext"]},
"Singularity.Normalization":{"kind":"def","axioms":[]},
"Singularity.ResolutionDimFourCharP":{"kind":"def","axioms":[]},
"Singularity.part_a":{"kind":"theorem","axioms":["propext"]}}}`)
	write(t, root, "records/mathlib.json", `{"mathlib":"`+version+`","commit":"56a0058","decls":{
"Set.IsWF.add":{"kind":"theorem","file":"Mathlib/Data/Finset/MulAntidiagonal.lean","line":36,"axioms":["propext","Classical.choice","Quot.sound"]},
"Set.AddAntidiagonal.finite_of_isWF":{"kind":"theorem","axioms":["propext"]},
"Mathlib.sorried":{"kind":"theorem","axioms":["sorryAx"]}}}`)
	return root
}

func TestMathlibStatus(t *testing.T) {
	root := mathlibFixture(t, "v4.35.0")
	write(t, root, "blueprint/nodes/SG00000006.yaml", "tag: SG00000006\nkind: lemma\ntitle: Whole\nstatement: s\ntier: T2\nlean:\n  statement: Set.IsWF.add\n  proof: Set.IsWF.add\n  mathlib: true\n")
	write(t, root, "blueprint/nodes/SG00000007.yaml", "tag: SG00000007\nkind: lemma\ntitle: Parts\nstatement: s\ntier: T2\nlean:\n  parts:\n    - part: (a)\n      proof: Set.IsWF.add\n      mathlib: true\n    - part: (b)\n      proof: Singularity.part_a\n")
	write(t, root, "blueprint/nodes/SG00000008.yaml", "tag: SG00000008\nkind: lemma\ntitle: Open part\nstatement: s\ntier: T2\nlean:\n  parts:\n    - part: (a)\n      proof: Set.AddAntidiagonal.finite_of_isWF\n      mathlib: true\n    - part: (b)\n")
	write(t, root, "blueprint/nodes/SG00000009.yaml", "tag: SG00000009\nkind: lemma\ntitle: Sorry\nstatement: s\ntier: T2\nlean:\n  statement: Mathlib.sorried\n  mathlib: true\n")
	p, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if probs := p.Check(); len(probs) != 0 {
		t.Fatalf("problems: %v", probs)
	}
	want := map[string]string{"SG00000006": Proved, "SG00000007": Proved, "SG00000008": Planned, "SG00000009": Stated}
	for tag, st := range want {
		if got := p.Node(tag).Status; got != st {
			t.Errorf("%s: status %s, want %s (%s)", tag, got, st, p.Node(tag).Why)
		}
	}
	if why := p.Node("SG00000008").Why; why != "part (b) has no Lean proof yet" {
		t.Errorf("the reason of a part with no proof: %s", why)
	}
	if d, ok := p.Decl("Set.IsWF.add", true); !ok || d.Line != 36 {
		t.Errorf("Decl does not find the Mathlib declaration: %v %v", d, ok)
	}
	if _, ok := p.Decl("Set.IsWF.add", false); ok {
		t.Errorf("Decl finds a Mathlib declaration in the Lean records")
	}
}

func TestMathlibCheck(t *testing.T) {
	root := mathlibFixture(t, "v4.34.0")
	write(t, root, "blueprint/nodes/SG00000006.yaml", "tag: SG00000006\nkind: lemma\ntitle: Unmarked\nstatement: s\ntier: T2\nlean:\n  statement: Set.IsWF.add\n")
	write(t, root, "blueprint/nodes/SG00000007.yaml", "tag: SG00000007\nkind: lemma\ntitle: Unknown\nstatement: s\ntier: T2\nlean:\n  parts:\n    - part: (a)\n      proof: Set.IsWF.nothing\n      mathlib: true\n    - part: (b)\n      mathlib: true\n")
	write(t, root, "blueprint/nodes/SG00000008.yaml", "tag: SG00000008\nkind: lemma\ntitle: No statement\nstatement: s\ntier: T2\nlean:\n  proof: Set.IsWF.add\n  mathlib: true\n")
	p, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	probs := strings.Join(p.Check(), "\n")
	for _, want := range []string{
		"Set.IsWF.add is a declaration of Mathlib; mark it mathlib",
		"Set.IsWF.nothing is marked mathlib, and records/mathlib.json does not have it",
		"the part (b) is marked mathlib and has no proof",
		"marked mathlib and has no statement",
		`the record is of Mathlib "v4.34.0", but records/lean.json pins Mathlib "v4.35.0"`,
	} {
		if !strings.Contains(probs, want) {
			t.Errorf("the check does not report %q:\n%s", want, probs)
		}
	}
	if err := os.Remove(filepath.Join(root, "records", "mathlib.json")); err != nil {
		t.Fatal(err)
	}
	if p, err = Load(root); err != nil {
		t.Fatal(err)
	}
	if probs := strings.Join(p.Check(), "\n"); !strings.Contains(probs, "there is no records/mathlib.json") {
		t.Errorf("the check does not report a missing Mathlib record:\n%s", probs)
	}
}
