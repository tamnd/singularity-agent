// Package blueprint reads the map of the singularity project: the nodes, the routes, the paper records and the Lean records.
//
// The map is a directed graph with no cycle. A node is a statement or a definition. An edge goes from a node to a node that it uses. The status of a node is computed from the Lean records of singularity-lean and is never written by hand.
package blueprint

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"go.yaml.in/yaml/v3"
)

// The kinds of a node.
var Kinds = []string{"definition", "theorem", "lemma", "conjecture", "example", "counterexample", "hypothesis"}

// The tiers of the corpus, spec 07.
var Tiers = []string{"T0", "T1", "T2", "T3", "T4", "T5", "T6", "T7", "T8", "S"}

// TierNames are the titles of the tiers. S is the tier of the statements of the problem.
var TierNames = map[string]string{
	"S":  "The statements of the problem",
	"T0": "References",
	"T1": "Commutative algebra and schemes",
	"T2": "Valuations",
	"T3": "Combinatorics",
	"T4": "Invariants in characteristic p",
	"T5": "Curves, surfaces and threefolds",
	"T6": "Local uniformization and patching",
	"T7": "Alterations",
	"T8": "Characteristic 0 and the modern methods",
}

// Status values, spec 08.3.
const (
	Planned   = "planned"    // no Lean statement yet
	Stated    = "stated"     // the Lean statement builds
	Defined   = "defined"    // a definition that builds with no sorry
	Proved    = "proved"     // a proof with the standard axioms only, and each node it uses is proved
	ProvedMod = "proved-mod" // a proof that takes named nodes as hypotheses
	Open      = "open"       // an open problem; no proof is claimed
	Refuted   = "refuted"    // the negation is proved
)

// Uses are the ways in which the project uses a paper. A "reuse" paper has a
// Lean proof that the project can depend on. A "bridge" paper connects two
// forms of the same statement.
var Uses = []string{"prove", "state", "ex", "read", "reuse", "bridge"}

// Statuses lists the status values in the order of the site.
var Statuses = []string{Proved, ProvedMod, Defined, Stated, Open, Refuted, Planned}

// StandardAxioms are the axioms that a proof may use.
var StandardAxioms = map[string]bool{"propext": true, "Classical.choice": true, "Quot.sound": true}

var tagRE = regexp.MustCompile(`^SG[0-9A-HJKMNP-TV-Z]{8}$`)
var routeRE = regexp.MustCompile(`^R[1-9]$`)
var keyRE = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9-]*$`)

// Source is a place in a paper.
type Source struct {
	Paper string `yaml:"paper" json:"paper"`
	Loc   string `yaml:"loc,omitempty" json:"loc,omitempty"`
}

// Lean names the declarations of a node in singularity-lean. A result that Lean proves in parts, with no one
// declaration of the whole, lists the parts instead of a statement and a proof. With Mathlib set, the statement,
// the proof and the negation are declarations of Mathlib, looked up in records/mathlib.json.
type Lean struct {
	Statement string `yaml:"statement,omitempty" json:"statement,omitempty"`
	Proof     string `yaml:"proof,omitempty" json:"proof,omitempty"`
	Negation  string `yaml:"negation,omitempty" json:"negation,omitempty"`
	Mathlib   bool   `yaml:"mathlib,omitempty" json:"mathlib,omitempty"`
	Parts     []Part `yaml:"parts,omitempty" json:"parts,omitempty"`
}

// Part is one labelled part of a result, such as "(a)", and the declaration that proves it: a declaration of
// singularity-lean, or of Mathlib when Mathlib is set. A part with no proof is not proved in Lean yet, and the node
// stays planned.
type Part struct {
	Part    string `yaml:"part" json:"part"`
	Proof   string `yaml:"proof,omitempty" json:"proof,omitempty"`
	Mathlib bool   `yaml:"mathlib,omitempty" json:"mathlib,omitempty"`
}

// Node is one file of blueprint/nodes/.
type Node struct {
	Tag        string   `yaml:"tag" json:"tag"`
	Kind       string   `yaml:"kind" json:"kind"`
	Title      string   `yaml:"title" json:"title"`
	Statement  string   `yaml:"statement" json:"statement"`
	Sources    []Source `yaml:"sources,omitempty" json:"sources,omitempty"`
	Uses       []string `yaml:"uses,omitempty" json:"uses,omitempty"`
	Hypotheses []string `yaml:"hypotheses,omitempty" json:"hypotheses,omitempty"` // the nodes that a proved-mod proof takes as hypotheses
	Lean       Lean     `yaml:"lean,omitempty" json:"lean,omitempty"`
	Tier       string   `yaml:"tier" json:"tier"`
	Route      []string `yaml:"route,omitempty" json:"route,omitempty"`
	Math2      string   `yaml:"math2,omitempty" json:"math2,omitempty"`
	Notes      string   `yaml:"notes,omitempty" json:"notes,omitempty"`

	File   string   `yaml:"-" json:"-"`
	Status string   `yaml:"-" json:"status"`
	Why    string   `yaml:"-" json:"why,omitempty"` // the reason for the status
	UsedBy []string `yaml:"-" json:"used_by,omitempty"`
}

// Route is one entry of blueprint/routes.yaml.
type Route struct {
	ID          string  `yaml:"id" json:"id"`
	Title       string  `yaml:"title" json:"title"`
	Weight      float64 `yaml:"weight" json:"weight"`
	Idea        string  `yaml:"idea" json:"idea"`
	Obstruction string  `yaml:"obstruction" json:"obstruction"`
	Known       string  `yaml:"known" json:"known"`
	First       string  `yaml:"first" json:"first"`
}

// Paper is one file of papers/.
type Paper struct {
	Key          string   `yaml:"key" json:"key"`
	Title        string   `yaml:"title" json:"title"`
	Authors      []string `yaml:"authors,omitempty" json:"authors,omitempty"`
	Where        string   `yaml:"where,omitempty" json:"where,omitempty"`
	Year         int      `yaml:"year,omitempty" json:"year,omitempty"`
	DOI          string   `yaml:"doi,omitempty" json:"doi,omitempty"`
	Arxiv        []string `yaml:"arxiv,omitempty" json:"arxiv,omitempty"`
	Tag          string   `yaml:"tag" json:"tag"` // P, S or U, spec 01
	Tier         string   `yaml:"tier" json:"tier"`
	Why          string   `yaml:"why" json:"why"`
	Lean         string   `yaml:"lean,omitempty" json:"lean,omitempty"` // what exists in Lean elsewhere
	Use          []string `yaml:"use,omitempty" json:"use,omitempty"`   // prove, state, ex, read
	Route        []string `yaml:"route,omitempty" json:"route,omitempty"`
	ExpertStatus string   `yaml:"expert_status,omitempty" json:"expert_status,omitempty"`
	Notes        string   `yaml:"notes,omitempty" json:"notes,omitempty"`

	File  string   `yaml:"-" json:"-"`
	Nodes []string `yaml:"-" json:"nodes,omitempty"` // the nodes that cite the paper
}

// Decl is one declaration in the Lean records.
type Decl struct {
	Kind   string   `json:"kind"`
	File   string   `json:"file,omitempty"`
	Line   int      `json:"line,omitempty"`
	Axioms []string `json:"axioms"`
	Type   string   `json:"type,omitempty"`
}

// Sorry reports whether the declaration depends on sorryAx.
func (d Decl) Sorry() bool {
	for _, a := range d.Axioms {
		if a == "sorryAx" {
			return true
		}
	}
	return false
}

// Clean reports whether the declaration uses the standard axioms only.
func (d Decl) Clean() bool {
	for _, a := range d.Axioms {
		if !StandardAxioms[a] {
			return false
		}
	}
	return true
}

// LeanRecord is records/lean.json: what the build of singularity-lean found.
type LeanRecord struct {
	Repository string          `json:"repository"`
	Commit     string          `json:"commit"`
	Toolchain  string          `json:"toolchain"`
	Mathlib    string          `json:"mathlib"`
	Built      string          `json:"built"`
	Decls      map[string]Decl `json:"decls"`
}

// MathlibRecord is records/mathlib.json: the declarations of Mathlib that the nodes cite, as the pinned Mathlib
// has them. Mathlib is the version of Mathlib, and it must be the mathlib of records/lean.json.
type MathlibRecord struct {
	Repository string          `json:"repository"`
	Mathlib    string          `json:"mathlib"`
	Commit     string          `json:"commit"`
	Toolchain  string          `json:"toolchain"`
	Built      string          `json:"built"`
	Decls      map[string]Decl `json:"decls"`
}

// Project is the whole map.
type Project struct {
	Root    string
	Nodes   []*Node
	Routes  []*Route
	Papers  []*Paper
	Lean    *LeanRecord
	Mathlib *MathlibRecord

	byTag   map[string]*Node
	byPaper map[string]*Paper
}

// Node returns the node with the tag, or nil.
func (p *Project) Node(tag string) *Node { return p.byTag[tag] }

// Paper returns the paper with the key, or nil.
func (p *Project) Paper(key string) *Paper { return p.byPaper[key] }

// Load reads the map from the root of the content repository. It does not check it; call Check for that.
func Load(root string) (*Project, error) {
	p := &Project{Root: root, byTag: map[string]*Node{}, byPaper: map[string]*Paper{}}
	files, err := yamlFiles(filepath.Join(root, "blueprint", "nodes"))
	if err != nil {
		return nil, err
	}
	for _, f := range files {
		var n Node
		if err := readYAML(f, &n); err != nil {
			return nil, err
		}
		n.File = rel(root, f)
		p.Nodes = append(p.Nodes, &n)
	}
	if err := readYAML(filepath.Join(root, "blueprint", "routes.yaml"), &p.Routes); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	files, err = yamlFiles(filepath.Join(root, "papers"))
	if err != nil {
		return nil, err
	}
	for _, f := range files {
		var pp Paper
		if err := readYAML(f, &pp); err != nil {
			return nil, err
		}
		pp.File = rel(root, f)
		p.Papers = append(p.Papers, &pp)
	}
	data, err := os.ReadFile(filepath.Join(root, "records", "lean.json")) // #nosec G304 -- a file of the content repository
	switch {
	case err == nil:
		var l LeanRecord
		if err := json.Unmarshal(data, &l); err != nil {
			return nil, fmt.Errorf("records/lean.json: %w", err)
		}
		p.Lean = &l
	case !errors.Is(err, fs.ErrNotExist):
		return nil, err
	}
	data, err = os.ReadFile(filepath.Join(root, "records", "mathlib.json")) // #nosec G304 -- a file of the content repository
	switch {
	case err == nil:
		var m MathlibRecord
		if err := json.Unmarshal(data, &m); err != nil {
			return nil, fmt.Errorf("records/mathlib.json: %w", err)
		}
		p.Mathlib = &m
	case !errors.Is(err, fs.ErrNotExist):
		return nil, err
	}
	sort.Slice(p.Nodes, func(i, j int) bool { return p.Nodes[i].Tag < p.Nodes[j].Tag })
	sort.Slice(p.Papers, func(i, j int) bool { return p.Papers[i].Key < p.Papers[j].Key })
	for _, n := range p.Nodes {
		if _, dup := p.byTag[n.Tag]; !dup {
			p.byTag[n.Tag] = n
		}
	}
	for _, pp := range p.Papers {
		if _, dup := p.byPaper[pp.Key]; !dup {
			p.byPaper[pp.Key] = pp
		}
	}
	p.link()
	p.status()
	return p, nil
}

// link fills the used-by lists and the nodes of each paper.
func (p *Project) link() {
	for _, n := range p.Nodes {
		for _, u := range n.Uses {
			if m := p.byTag[u]; m != nil {
				m.UsedBy = append(m.UsedBy, n.Tag)
			}
		}
		for _, s := range n.Sources {
			if pp := p.byPaper[s.Paper]; pp != nil && !contains(pp.Nodes, n.Tag) {
				pp.Nodes = append(pp.Nodes, n.Tag)
			}
		}
	}
}

// decl looks up a declaration in records/lean.json, or in records/mathlib.json when mathlib is set.
func (p *Project) decl(name string, mathlib bool) (Decl, bool) {
	if name == "" {
		return Decl{}, false
	}
	if mathlib {
		if p.Mathlib == nil {
			return Decl{}, false
		}
		d, ok := p.Mathlib.Decls[name]
		return d, ok
	}
	if p.Lean == nil {
		return Decl{}, false
	}
	d, ok := p.Lean.Decls[name]
	return d, ok
}

// Decl returns the record of a declaration that a node cites: of Mathlib when mathlib is set, of singularity-lean
// otherwise.
func (p *Project) Decl(name string, mathlib bool) (Decl, bool) { return p.decl(name, mathlib) }

func records(mathlib bool) string {
	if mathlib {
		return "the Mathlib record"
	}
	return "the Lean records"
}

// status computes the status of each node. A proof counts only when each node it uses is proved too; otherwise the node is proved-mod.
func (p *Project) status() {
	state := map[string]int{} // 0 not seen, 1 in progress, 2 done
	var visit func(n *Node)
	visit = func(n *Node) {
		if state[n.Tag] != 0 {
			return
		}
		state[n.Tag] = 1
		for _, u := range n.Uses {
			if m := p.byTag[u]; m != nil {
				visit(m)
			}
		}
		n.Status, n.Why = p.own(n)
		if n.Status == Proved {
			for _, u := range n.Uses {
				m := p.byTag[u]
				if m == nil {
					continue
				}
				if m.Status != Proved && m.Status != Defined {
					n.Status, n.Why = ProvedMod, "the proof is complete, but the node "+m.Tag+" that it uses is "+m.Status
					break
				}
			}
		}
		state[n.Tag] = 2
	}
	for _, n := range p.Nodes {
		visit(n)
	}
}

// own is the status of a node from its own Lean declarations, before the nodes it uses.
func (p *Project) own(n *Node) (string, string) {
	if n.Lean.Negation != "" {
		if d, ok := p.decl(n.Lean.Negation, n.Lean.Mathlib); ok && !d.Sorry() && d.Clean() {
			return Refuted, "the negation " + n.Lean.Negation + " is proved"
		}
	}
	if n.Lean.Statement == "" && len(n.Lean.Parts) > 0 {
		return p.parts(n)
	}
	st, ok := p.decl(n.Lean.Statement, n.Lean.Mathlib)
	if !ok {
		if n.Lean.Statement == "" {
			return Planned, "no Lean statement yet"
		}
		return Planned, records(n.Lean.Mathlib) + " have no declaration " + n.Lean.Statement
	}
	if n.Lean.Proof != "" {
		if d, ok := p.decl(n.Lean.Proof, n.Lean.Mathlib); ok {
			switch {
			case d.Sorry():
				return Stated, "the proof " + n.Lean.Proof + " has a sorry"
			case !d.Clean():
				return Stated, "the proof " + n.Lean.Proof + " uses an axiom that is not standard"
			case len(n.Hypotheses) > 0:
				return ProvedMod, "the proof takes " + strings.Join(n.Hypotheses, ", ") + " as hypotheses"
			}
			return Proved, "the proof " + n.Lean.Proof + " uses the standard axioms only"
		}
		return Stated, records(n.Lean.Mathlib) + " have no proof " + n.Lean.Proof
	}
	if n.Kind == "definition" {
		if !st.Sorry() && st.Clean() {
			return Defined, "the definition builds with the standard axioms only"
		}
		return Stated, "the definition has a sorry"
	}
	if n.Kind == "conjecture" {
		return Open, "an open problem; no proof is claimed"
	}
	if n.Kind == "hypothesis" {
		return Stated, "a published result, stated as a named Prop and not proved yet"
	}
	return Stated, "the statement builds; there is no proof yet"
}

// parts is the status of a node that Lean proves in parts: proved when every part has a proof with no sorry and
// the standard axioms only, planned while a part has no proof or its proof is not in the records.
func (p *Project) parts(n *Node) (string, string) {
	for _, pt := range n.Lean.Parts {
		if pt.Proof == "" {
			return Planned, "part " + pt.Part + " has no Lean proof yet"
		}
	}
	for _, pt := range n.Lean.Parts {
		d, ok := p.decl(pt.Proof, pt.Mathlib)
		switch {
		case !ok:
			return Planned, records(pt.Mathlib) + " have no declaration " + pt.Proof + " for part " + pt.Part
		case d.Sorry():
			return Stated, "the proof " + pt.Proof + " of part " + pt.Part + " has a sorry"
		case !d.Clean():
			return Stated, "the proof " + pt.Proof + " of part " + pt.Part + " uses an axiom that is not standard"
		}
	}
	if len(n.Hypotheses) > 0 {
		return ProvedMod, "the proofs of the parts take " + strings.Join(n.Hypotheses, ", ") + " as hypotheses"
	}
	return Proved, fmt.Sprintf("the proofs of all %d parts use the standard axioms only", len(n.Lean.Parts))
}

// Counts returns the number of nodes for each status.
func (p *Project) Counts() map[string]int {
	c := map[string]int{}
	for _, n := range p.Nodes {
		c[n.Status]++
	}
	return c
}

// Check returns the problems of the map: bad tags, unknown references, cycles, duplicates and missing fields.
func (p *Project) Check() []string {
	var out []string
	bad := func(file, format string, args ...any) {
		out = append(out, file+": "+fmt.Sprintf(format, args...))
	}
	seen := map[string]string{}
	for _, n := range p.Nodes {
		if !tagRE.MatchString(n.Tag) {
			bad(n.File, "the tag %q is not SG and 8 characters of base 32", n.Tag)
		}
		if f, dup := seen[n.Tag]; dup {
			bad(n.File, "the tag %s is also in %s", n.Tag, f)
		}
		seen[n.Tag] = n.File
		if want := n.Tag + ".yaml"; filepath.Base(n.File) != want {
			bad(n.File, "the file name must be %s", want)
		}
		if !contains(Kinds, n.Kind) {
			bad(n.File, "the kind %q is not one of %s", n.Kind, strings.Join(Kinds, ", "))
		}
		if !contains(Tiers, n.Tier) {
			bad(n.File, "the tier %q is not one of %s", n.Tier, strings.Join(Tiers, ", "))
		}
		if strings.TrimSpace(n.Title) == "" || strings.TrimSpace(n.Statement) == "" {
			bad(n.File, "the node needs a title and a statement")
		}
		for _, u := range n.Uses {
			if p.byTag[u] == nil {
				bad(n.File, "uses %s, which is not a node", u)
			}
		}
		for _, h := range n.Hypotheses {
			if p.byTag[h] == nil {
				bad(n.File, "the hypothesis %s is not a node", h)
			}
		}
		if n.Lean.Statement != "" && len(n.Lean.Parts) > 0 {
			bad(n.File, "the lean block has both a statement and parts")
		}
		for _, pt := range n.Lean.Parts {
			if strings.TrimSpace(pt.Part) == "" {
				bad(n.File, "a part of the lean block needs a label")
			}
			if pt.Mathlib && strings.TrimSpace(pt.Proof) == "" {
				bad(n.File, "the part %s is marked mathlib and has no proof", pt.Part)
			}
		}
		if n.Lean.Mathlib && n.Lean.Statement == "" {
			bad(n.File, "the lean block is marked mathlib and has no statement")
		}
		for _, c := range n.cites() {
			p.checkCite(n, c, bad)
		}
		for _, s := range n.Sources {
			if p.byPaper[s.Paper] == nil {
				bad(n.File, "cites %s, which is not a paper record", s.Paper)
			}
		}
		for _, r := range n.Route {
			if !routeRE.MatchString(r) || p.route(r) == nil {
				bad(n.File, "the route %q is not in blueprint/routes.yaml", r)
			}
		}
	}
	if p.Mathlib != nil && p.Lean != nil && p.Mathlib.Mathlib != p.Lean.Mathlib {
		out = append(out, fmt.Sprintf("records/mathlib.json: the record is of Mathlib %q, but records/lean.json pins Mathlib %q",
			p.Mathlib.Mathlib, p.Lean.Mathlib))
	}
	if c := p.cycle(); c != nil {
		out = append(out, "blueprint/nodes: the uses have a cycle: "+strings.Join(c, " -> "))
	}
	keys := map[string]string{}
	for _, pp := range p.Papers {
		if !keyRE.MatchString(pp.Key) {
			bad(pp.File, "the key %q has a character that is not a letter, a digit or a hyphen", pp.Key)
		}
		if f, dup := keys[pp.Key]; dup {
			bad(pp.File, "the key %s is also in %s", pp.Key, f)
		}
		keys[pp.Key] = pp.File
		if want := pp.Key + ".yaml"; filepath.Base(pp.File) != want {
			bad(pp.File, "the file name must be %s", want)
		}
		if !contains([]string{"P", "S", "U"}, pp.Tag) {
			bad(pp.File, "the tag %q is not P, S or U", pp.Tag)
		}
		if !contains(Tiers, pp.Tier) {
			bad(pp.File, "the tier %q is not one of %s", pp.Tier, strings.Join(Tiers, ", "))
		}
		if strings.TrimSpace(pp.Title) == "" || strings.TrimSpace(pp.Why) == "" {
			bad(pp.File, "the record needs a title and a reason")
		}
		for _, u := range pp.Use {
			if !contains(Uses, u) {
				bad(pp.File, "the use %q is not one of %s", u, strings.Join(Uses, ", "))
			}
		}
	}
	ids := map[string]bool{}
	for _, r := range p.Routes {
		if !routeRE.MatchString(r.ID) || ids[r.ID] {
			out = append(out, fmt.Sprintf("blueprint/routes.yaml: the route id %q is bad or used twice", r.ID))
		}
		ids[r.ID] = true
	}
	return out
}

// Cite is one declaration that a node names, with the record that it belongs to.
type Cite struct {
	Name    string
	Mathlib bool
}

// cites are the declarations of the lean block of a node, with the record of each.
func (n *Node) cites() []Cite {
	var out []Cite
	for _, name := range []string{n.Lean.Statement, n.Lean.Proof, n.Lean.Negation} {
		if name != "" {
			out = append(out, Cite{name, n.Lean.Mathlib})
		}
	}
	for _, pt := range n.Lean.Parts {
		if pt.Proof != "" {
			out = append(out, Cite{pt.Proof, pt.Mathlib})
		}
	}
	return out
}

// checkCite reports a declaration marked mathlib that the Mathlib record does not have, and a declaration not
// marked mathlib that the Mathlib record has and the Lean records do not.
func (p *Project) checkCite(n *Node, c Cite, bad func(file, format string, args ...any)) {
	_, inLean := p.decl(c.Name, false)
	_, inMathlib := p.decl(c.Name, true)
	switch {
	case c.Mathlib && p.Mathlib == nil:
		bad(n.File, "%s is marked mathlib, and there is no records/mathlib.json", c.Name)
	case c.Mathlib && !inMathlib:
		bad(n.File, "%s is marked mathlib, and records/mathlib.json does not have it", c.Name)
	case !c.Mathlib && inMathlib && !inLean:
		bad(n.File, "%s is a declaration of Mathlib; mark it mathlib", c.Name)
	}
}

func (p *Project) route(id string) *Route {
	for _, r := range p.Routes {
		if r.ID == id {
			return r
		}
	}
	return nil
}

// cycle returns a cycle of the uses, or nil.
func (p *Project) cycle() []string {
	state := map[string]int{}
	var stack []string
	var found []string
	var visit func(t string) bool
	visit = func(t string) bool {
		state[t] = 1
		stack = append(stack, t)
		if n := p.byTag[t]; n != nil {
			for _, u := range n.Uses {
				if state[u] == 1 {
					for i, s := range stack {
						if s == u {
							found = append(append([]string(nil), stack[i:]...), u)
						}
					}
					return true
				}
				if state[u] == 0 && p.byTag[u] != nil && visit(u) {
					return true
				}
			}
		}
		stack = stack[:len(stack)-1]
		state[t] = 2
		return false
	}
	for _, n := range p.Nodes {
		if state[n.Tag] == 0 && visit(n.Tag) {
			return found
		}
	}
	return nil
}

func yamlFiles(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".yaml") {
			out = append(out, filepath.Join(dir, e.Name()))
		}
	}
	sort.Strings(out)
	return out, nil
}

func readYAML(path string, v any) error {
	data, err := os.ReadFile(path) // #nosec G304 -- a file of the content repository
	if err != nil {
		return err
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(v); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

func rel(root, f string) string {
	r, err := filepath.Rel(root, f)
	if err != nil {
		return f
	}
	return filepath.ToSlash(r)
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
