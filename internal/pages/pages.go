// Package pages is the family's mini wiki: Markdown pages with per-page read
// and edit rights, revisions and tickable checklists.
package pages

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/tiliavir/allmend/internal/account"
	"github.com/tiliavir/allmend/internal/id"
)

// Page is one wiki page.
type Page struct {
	ID        string
	Slug      string
	ParentID  string // "" for a top-level page
	Position  int    // order among the pages with the same parent
	Title     string
	Body      string // Markdown
	Version   int    // increases with every save
	OwnerID   string
	ReadAll   bool     // everyone with module access may read
	WriteAll  bool     // everyone with module access may edit
	Readers   []string // account ids, when !ReadAll
	Writers   []string // account ids, when !WriteAll
	CreatedAt time.Time
	UpdatedAt time.Time
	UpdatedBy string
}

// Errors.
var (
	ErrNotFound  = errors.New("page not found")
	ErrForbidden = errors.New("no access to page")
	ErrConflict  = errors.New("page changed meanwhile")
	ErrInvalid   = errors.New("page invalid")
	ErrNoTask    = errors.New("checklist item not found")
	ErrAmbiguous = errors.New("checklist item ambiguous")
	ErrPlace     = errors.New("page cannot be placed there")
)

// Limits.
const (
	MaxTitle = 120
	MaxBody  = 200_000
)

// CanRead reports whether a may read p.
func (p Page) CanRead(a account.Account) bool {
	return p.CanWrite(a) || p.ReadAll || slices.Contains(p.Readers, a.ID)
}

// CanWrite reports whether a may edit p.
func (p Page) CanWrite(a account.Account) bool {
	return p.OwnerID == a.ID || p.WriteAll || slices.Contains(p.Writers, a.ID)
}

// CanManage reports whether a may change rights or delete p.
func (p Page) CanManage(a account.Account) bool { return p.OwnerID == a.ID || a.IsAdmin }

// Revision is a saved state of a page.
type Revision struct {
	Version   int
	Title     string
	Body      string
	AuthorID  string
	CreatedAt time.Time
}

// Repository stores pages. Update must fail with ErrConflict when the stored
// version is not want; every successful Insert/Update also stores a revision.
// Insert puts the page last among its siblings. Move must fail with ErrPlace
// when parentID is the page itself, one of its descendants or not a page, or
// when beforeID is not a child of parentID; it renumbers the siblings. Delete
// hands the children of the deleted page to its parent.
type Repository interface {
	List(ctx context.Context) ([]Page, error) // without deleted pages, by parent and position
	BySlug(ctx context.Context, slug string) (Page, error)
	SlugExists(ctx context.Context, slug string) (bool, error)
	Insert(ctx context.Context, p Page) error
	Update(ctx context.Context, p Page, want int) error
	SetRights(ctx context.Context, ps ...Page) error // all in one transaction
	// Move also stores the rights of the pages in rights, in the same transaction.
	Move(ctx context.Context, pageID, parentID, beforeID string, rights []Page) error
	Delete(ctx context.Context, pageID, by string, at time.Time) error // soft delete
	Revisions(ctx context.Context, pageID string) ([]Revision, error)
}

// Service implements page use cases. Module access is checked by the caller.
type Service struct {
	Repo Repository
	Now  func() time.Time
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

// Readable lists the pages a may read.
func (s *Service) Readable(ctx context.Context, a account.Account) ([]Page, error) {
	all, err := s.Repo.List(ctx)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(all, func(p Page) bool { return !p.CanRead(a) }), nil
}

// Get returns the page if a may read it.
func (s *Service) Get(ctx context.Context, a account.Account, slug string) (Page, error) {
	p, err := s.Repo.BySlug(ctx, slug)
	if err != nil {
		return p, err
	}
	if !p.CanRead(a) {
		return Page{}, ErrNotFound // do not reveal that the page exists
	}
	return p, nil
}

func validate(title, body string) (string, string, error) {
	title = strings.TrimSpace(title)
	body = strings.ReplaceAll(body, "\r\n", "\n")
	if title == "" || len([]rune(title)) > MaxTitle || len(body) > MaxBody {
		return title, body, ErrInvalid
	}
	return title, body, nil
}

// Recent lists the n pages a may read that changed last.
func (s *Service) Recent(ctx context.Context, a account.Account, n int) ([]Page, error) {
	ps, err := s.Readable(ctx, a)
	if err != nil {
		return nil, err
	}
	slices.SortStableFunc(ps, func(x, y Page) int { return y.UpdatedAt.Compare(x.UpdatedAt) })
	return ps[:min(len(ps), n)], nil
}

// Node is a page in the tree with its children in order.
type Node struct {
	Page     Page
	Children []Node
}

// Tree arranges the pages a may read by parent and position. Whoever may read
// a page may read its parent; should that ever not hold, the page is shown at
// the top level so a hidden title never leaks.
func (s *Service) Tree(ctx context.Context, a account.Account) ([]Node, error) {
	ps, err := s.Readable(ctx, a)
	if err != nil {
		return nil, err
	}
	return tree(ps), nil
}

func tree(ps []Page) []Node {
	seen := map[string]bool{}
	for _, p := range ps {
		seen[p.ID] = true
	}
	kids := map[string][]Page{}
	for _, p := range ps {
		parent := p.ParentID
		if !seen[parent] {
			parent = ""
		}
		kids[parent] = append(kids[parent], p)
	}
	var build func(parent string) []Node
	build = func(parent string) []Node {
		list := kids[parent]
		slices.SortStableFunc(list, byPosition)
		var out []Node
		for _, p := range list {
			out = append(out, Node{Page: p, Children: build(p.ID)})
		}
		return out
	}
	return build("")
}

// Ancestors returns the pages above p that a may read, top first; the chain
// stops at the first page a may not read.
func (s *Service) Ancestors(ctx context.Context, a account.Account, p Page) ([]Page, error) {
	ps, err := s.Readable(ctx, a)
	if err != nil {
		return nil, err
	}
	byID := map[string]Page{}
	for _, x := range ps {
		byID[x.ID] = x
	}
	var out []Page
	for id := p.ParentID; id != ""; {
		x, ok := byID[id]
		if !ok || len(out) > len(ps) {
			break
		}
		out = append(out, x)
		id = x.ParentID
	}
	slices.Reverse(out)
	return out, nil
}

// Children returns the pages directly below p that a may read, in order.
func (s *Service) Children(ctx context.Context, a account.Account, p Page) ([]Page, error) {
	ps, err := s.Readable(ctx, a)
	if err != nil {
		return nil, err
	}
	ps = slices.DeleteFunc(ps, func(x Page) bool { return x.ParentID != p.ID })
	slices.SortStableFunc(ps, byPosition)
	return ps, nil
}

func byPosition(x, y Page) int {
	if x.Position != y.Position {
		return x.Position - y.Position
	}
	return strings.Compare(x.Title, y.Title)
}

// ByID returns the page with id if a may read it, else ErrPlace.
func (s *Service) ByID(ctx context.Context, a account.Account, id string) (Page, error) {
	return s.readableByID(ctx, a, id)
}

func (s *Service) readableByID(ctx context.Context, a account.Account, id string) (Page, error) {
	ps, err := s.Readable(ctx, a)
	if err != nil {
		return Page{}, err
	}
	i := slices.IndexFunc(ps, func(p Page) bool { return p.ID == id })
	if i < 0 {
		return Page{}, ErrPlace
	}
	return ps[i], nil
}

// Create adds a page owned by a with rights r, as the last child of parentID
// ("" for the top level), which a must be able to read.
func (s *Service) Create(ctx context.Context, a account.Account, parentID, title, body string, r Rights) (Page, error) {
	title, body, err := validate(title, body)
	if err != nil {
		return Page{Title: title, Body: body}, err
	}
	limit := Audience{All: true}
	if parentID != "" {
		parent, err := s.readableByID(ctx, a, parentID)
		if err != nil {
			return Page{Title: title, Body: body}, err
		}
		limit = parent.Audience()
	}
	if !(Page{OwnerID: a.ID, ReadAll: r.ReadAll, WriteAll: r.WriteAll, Readers: r.Readers, Writers: r.Writers}).Audience().within(limit) {
		return Page{Title: title, Body: body}, ErrWider
	}
	slug, err := s.uniqueSlug(ctx, title)
	if err != nil {
		return Page{}, err
	}
	now := s.now()
	p := Page{ID: id.New(), Slug: slug, ParentID: parentID, Title: title, Body: body, Version: 1, OwnerID: a.ID,
		CreatedAt: now, UpdatedAt: now, UpdatedBy: a.ID}
	p.apply(r)
	return p, s.Repo.Insert(ctx, p)
}

// Save writes new title and body if the page is still at version base.
func (s *Service) Save(ctx context.Context, a account.Account, slug string, base int, title, body string) (Page, error) {
	p, err := s.Get(ctx, a, slug)
	if err != nil {
		return p, err
	}
	if !p.CanWrite(a) {
		return p, ErrForbidden
	}
	title, body, err = validate(title, body)
	if err != nil {
		return p, err
	}
	if p.Version != base {
		return p, ErrConflict
	}
	if title == p.Title && body == p.Body {
		return p, nil
	}
	p.Title, p.Body, p.Version, p.UpdatedAt, p.UpdatedBy = title, body, base+1, s.now(), a.ID
	return p, s.Repo.Update(ctx, p, base)
}

// Rights are who may read and edit a page.
type Rights struct {
	ReadAll, WriteAll bool
	Readers, Writers  []string
}

// Public lets everyone with access read and edit; the default for new pages.
var Public = Rights{ReadAll: true, WriteAll: true}

// apply sets p's rights from r: whoever may edit may also read, and the
// account lists are kept only where they matter.
func (p *Page) apply(r Rights) {
	p.ReadAll, p.WriteAll = r.ReadAll || r.WriteAll, r.WriteAll
	p.Readers, p.Writers = nil, nil
	if !p.ReadAll {
		p.Readers = uniq(r.Readers)
	}
	if !p.WriteAll {
		p.Writers = uniq(r.Writers)
	}
}

// SetRights replaces who may read and edit the page; only its owner or an
// admin may. The page may not be readable by more than its parent. Subpages
// readable by more are narrowed to it in the same transaction and returned;
// if that would lock an owner out of their own page, nothing changes.
func (s *Service) SetRights(ctx context.Context, a account.Account, slug string, r Rights) (Page, []Page, error) {
	p, err := s.Get(ctx, a, slug)
	if err != nil {
		return p, nil, err
	}
	if !p.CanManage(a) {
		return p, nil, ErrForbidden
	}
	all, err := s.Repo.List(ctx)
	if err != nil {
		return p, nil, err
	}
	p.apply(r)
	if p.ParentID != "" {
		i := slices.IndexFunc(all, func(x Page) bool { return x.ID == p.ParentID })
		if i < 0 {
			return p, nil, ErrPlace
		}
		if !p.Audience().within(all[i].Audience()) {
			return p, nil, ErrWider
		}
	}
	changed, locked := cascade(all, p)
	if len(locked) > 0 {
		return p, nil, &LockedError{Pages: locked}
	}
	return p, changed, s.Repo.SetRights(ctx, append([]Page{p}, changed...)...)
}

// Parent returns p's parent, the limit of p's rights, ErrNotFound for a
// top-level page. It comes regardless of whether a may read it, but then
// only with its rights: no slug, title or text.
func (s *Service) Parent(ctx context.Context, a account.Account, p Page) (Page, error) {
	if p.ParentID == "" {
		return Page{}, ErrNotFound
	}
	all, err := s.Repo.List(ctx)
	if err != nil {
		return Page{}, err
	}
	i := slices.IndexFunc(all, func(x Page) bool { return x.ID == p.ParentID })
	if i < 0 {
		return Page{}, ErrNotFound
	}
	parent := all[i]
	if !parent.CanRead(a) {
		parent.Slug, parent.Title, parent.Body = "", "", ""
	}
	return parent, nil
}

// checkTarget: a may read the new parent and the page to stand before,
// which must be another child of that parent.
func (s *Service) checkTarget(ctx context.Context, a account.Account, p Page, parentID, beforeID string) error {
	if parentID != "" {
		if _, err := s.readableByID(ctx, a, parentID); err != nil {
			return err
		}
	}
	if beforeID == "" {
		return nil
	}
	b, err := s.readableByID(ctx, a, beforeID)
	if err != nil {
		return err
	}
	if b.ParentID != parentID || b.ID == p.ID {
		return ErrPlace
	}
	return nil
}

// audienceOf is who may read below parentID ("" = everyone).
func audienceOf(all []Page, parentID string) (Audience, error) {
	if parentID == "" {
		return Audience{All: true}, nil
	}
	i := slices.IndexFunc(all, func(x Page) bool { return x.ID == parentID })
	if i < 0 {
		return Audience{}, ErrPlace
	}
	return all[i].Audience(), nil
}

// Move places the page below parentID ("" for the top level), right before
// its child beforeID ("" for last). a must be able to edit the page and read
// the new parent and beforeID. The page's content and version stay as they are.
// Below a parent readable by fewer people, the page and its subpages are
// narrowed to it in the same transaction and returned; that needs the right
// to manage the page, and is refused if an owner would lose their page.
func (s *Service) Move(ctx context.Context, a account.Account, slug, parentID, beforeID string) (Page, []Page, error) {
	p, err := s.Get(ctx, a, slug)
	if err != nil {
		return p, nil, err
	}
	if !p.CanWrite(a) {
		return p, nil, ErrForbidden
	}
	if err := s.checkTarget(ctx, a, p, parentID, beforeID); err != nil {
		return p, nil, err
	}
	all, err := s.Repo.List(ctx)
	if err != nil {
		return p, nil, err
	}
	limit, err := audienceOf(all, parentID)
	if err != nil {
		return p, nil, err
	}
	if !limit.Has(p.OwnerID) {
		return p, nil, &LockedError{Pages: []Page{p}}
	}
	q, narrowed := fit(p, limit)
	changed, locked := cascade(all, q)
	if len(locked) > 0 {
		return p, nil, &LockedError{Pages: locked}
	}
	if narrowed {
		changed = append([]Page{q}, changed...)
	}
	if len(changed) > 0 && !p.CanManage(a) {
		return p, nil, ErrManage
	}
	if err := s.Repo.Move(ctx, p.ID, parentID, beforeID, changed); err != nil {
		return p, nil, err
	}
	q.ParentID = parentID
	return q, changed, nil
}

// Delete hides a page; its revisions stay in the database. Its children move
// up to its parent.
func (s *Service) Delete(ctx context.Context, a account.Account, slug string) error {
	p, err := s.Get(ctx, a, slug)
	if err != nil {
		return err
	}
	if !p.CanManage(a) {
		return ErrForbidden
	}
	return s.Repo.Delete(ctx, p.ID, a.ID, s.now())
}

// Revisions lists a page's saved states, newest first.
func (s *Service) Revisions(ctx context.Context, a account.Account, slug string) (Page, []Revision, error) {
	p, err := s.Get(ctx, a, slug)
	if err != nil {
		return p, nil, err
	}
	rs, err := s.Repo.Revisions(ctx, p.ID)
	return p, rs, err
}

// Toggle ticks or unticks the checklist item on line (0-based) whose text is
// text. If the page changed since version, the item is found by its text.
func (s *Service) Toggle(ctx context.Context, a account.Account, slug string, version, line int, text string) (Page, error) {
	p, err := s.Get(ctx, a, slug)
	if err != nil {
		return p, err
	}
	if !p.CanWrite(a) {
		return p, ErrForbidden
	}
	lines := strings.Split(p.Body, "\n")
	target := line
	if p.Version != version || !isTask(lines, line, text) {
		if target, err = findTask(lines, text); err != nil {
			return p, err
		}
	}
	lines[target] = toggleLine(lines[target])
	base := p.Version
	p.Body, p.Version, p.UpdatedAt, p.UpdatedBy = strings.Join(lines, "\n"), base+1, s.now(), a.ID
	return p, s.Repo.Update(ctx, p, base)
}

// isTask reports whether lines[i] is the task item text.
func isTask(lines []string, i int, text string) bool {
	if i < 0 || i >= len(lines) {
		return false
	}
	t, ok := TaskText(lines[i])
	return ok && t == text
}

// findTask is the line of the only task item text.
func findTask(lines []string, text string) (int, error) {
	target := -1
	for i := range lines {
		if !isTask(lines, i, text) {
			continue
		}
		if target >= 0 {
			return -1, ErrAmbiguous
		}
		target = i
	}
	if target < 0 {
		return -1, ErrNoTask
	}
	return target, nil
}

// TaskText returns the text of a Markdown task list item ("- [ ] text").
func TaskText(line string) (string, bool) {
	i := taskBox(line)
	if i < 0 {
		return "", false
	}
	return strings.TrimSpace(line[i+3:]), true
}

// taskBox returns the index of "[" of the checkbox, or -1.
func taskBox(line string) int {
	i := skipAny(line, 0, " \t>")
	if i = listMarker(line, i); i < 0 {
		return -1
	}
	if i >= len(line) || (line[i] != ' ' && line[i] != '\t') {
		return -1
	}
	i = skipAny(line, i, " \t")
	if i+2 >= len(line) || line[i] != '[' || line[i+2] != ']' || !strings.ContainsRune(" xX", rune(line[i+1])) {
		return -1
	}
	if i+3 < len(line) && line[i+3] != ' ' && line[i+3] != '\t' {
		return -1
	}
	return i
}

// skipAny skips the characters of set in line from i on.
func skipAny(line string, i int, set string) int {
	for i < len(line) && strings.IndexByte(set, line[i]) >= 0 {
		i++
	}
	return i
}

// listMarker returns the index after the list marker ("-", "*", "+", "1."
// or "1)") at i, or -1.
func listMarker(line string, i int) int {
	if i < len(line) && strings.ContainsRune("-*+", rune(line[i])) {
		return i + 1
	}
	j := skipAny(line, i, "0123456789")
	if j == i || j >= len(line) || (line[j] != '.' && line[j] != ')') {
		return -1
	}
	return j + 1
}

func toggleLine(line string) string {
	i := taskBox(line)
	mark := byte('x')
	if line[i+1] != ' ' {
		mark = ' '
	}
	return line[:i+1] + string(mark) + line[i+2:]
}

func (s *Service) uniqueSlug(ctx context.Context, title string) (string, error) {
	base := Slugify(title)
	slug := base
	for n := 2; ; n++ {
		exists, err := s.Repo.SlugExists(ctx, slug)
		if err != nil {
			return "", err
		}
		if !exists && !reserved[slug] {
			return slug, nil
		}
		slug = base + "-" + itoa(n)
	}
}

var reserved = map[string]bool{"neu": true}

// Slugify makes a URL-safe lowercase slug ("Netzwerk & NAS" → "netzwerk-nas").
func Slugify(s string) string {
	r := strings.NewReplacer("ä", "ae", "ö", "oe", "ü", "ue", "Ä", "ae", "Ö", "oe", "Ü", "ue", "ß", "ss")
	s = strings.ToLower(r.Replace(s))
	var b strings.Builder
	dash := false
	for _, c := range s {
		switch {
		case c < unicode.MaxASCII && (unicode.IsLetter(c) || unicode.IsDigit(c)):
			b.WriteRune(c)
			dash = false
		case b.Len() > 0 && !dash:
			b.WriteByte('-')
			dash = true
		}
	}
	out := strings.TrimSuffix(b.String(), "-")
	if len(out) > 60 {
		out = strings.TrimSuffix(out[:60], "-")
	}
	if out == "" {
		return "seite"
	}
	return out
}

func itoa(n int) string {
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}

func uniq(ids []string) []string {
	out := slices.Clone(ids)
	slices.Sort(out)
	return slices.Compact(out)
}
