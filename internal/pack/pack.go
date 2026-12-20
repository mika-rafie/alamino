package pack

import (
	"errors"
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// The layout of the fs.FS a Library is read from. It is the layout of
// swarm-forge with the swarmforge/ folder of each branch put in its place:
// the shared articles of the main branch under SharedDir, and the folder of
// each pack branch under PacksDir/<pack>.
const (
	SharedDir        = "shared"
	PacksDir         = "packs"
	ConstitutionFile = "constitution.prompt"
	ArticlesDir      = "constitution/articles"
	RolesDir         = "roles"
	PromptExt        = ".prompt"
)

var packName = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// Article is one file of a constitution's articles.
type Article struct {
	// Name is the file name, such as "workflow.prompt".
	Name string
	// Shared is whether the article is one every pack shares rather than
	// one of the pack's own.
	Shared bool
	Text   string
}

// Pack is one pack: its roles in order and the files they are given.
type Pack struct {
	name         string
	roles        []Role
	prompts      map[string]string
	constitution string
	articles     []Article
}

// Library is the packs an fs.FS holds, read and checked whole.
type Library struct {
	packs []*Pack
}

// Open reads every pack of fsys, laid out as the constants of this package
// say, and refuses the whole library when one pack or one shared article
// is wrong, saying which file.
//
// Each pack is read from its own folder, so two packs with a role of the
// same name each give that role their own role file. A pack's role files
// are exactly one per role of its configuration. A pack may not carry an
// article of the name of a shared one, so no pack replaces what they share.
func Open(fsys fs.FS) (*Library, error) {
	shared, err := readArticles(fsys, path.Join(SharedDir, ArticlesDir), true, true)
	if err != nil {
		return nil, err
	}
	entries, err := fs.ReadDir(fsys, PacksDir)
	if err != nil {
		return nil, fmt.Errorf("read the packs: %w", err)
	}
	lib := &Library{}
	for _, e := range entries {
		dir := path.Join(PacksDir, e.Name())
		if !e.IsDir() {
			return nil, fmt.Errorf("%s: only a folder per pack may be in %s", dir, PacksDir)
		}
		if !packName.MatchString(e.Name()) {
			return nil, fmt.Errorf("%s: a pack name holds only lower-case letters, digits and single hyphens between them", dir)
		}
		p, err := readPack(fsys, dir, e.Name(), shared)
		if err != nil {
			return nil, err
		}
		lib.packs = append(lib.packs, p)
	}
	if len(lib.packs) == 0 {
		return nil, fmt.Errorf("%s holds no pack", PacksDir)
	}
	return lib, nil
}

// Names returns the name of every pack, sorted.
func (l *Library) Names() []string {
	out := make([]string, len(l.packs))
	for i, p := range l.packs {
		out[i] = p.name
	}
	return out
}

// Pack returns the pack of that name.
func (l *Library) Pack(name string) (*Pack, bool) {
	for _, p := range l.packs {
		if p.name == name {
			return p, true
		}
	}
	return nil, false
}

func readPack(fsys fs.FS, dir, name string, shared []Article) (*Pack, error) {
	confPath := path.Join(dir, ConfigFile)
	conf, err := fs.ReadFile(fsys, confPath)
	if err != nil {
		return nil, fmt.Errorf("read the configuration of pack %s: %w", name, err)
	}
	roles, err := ParseConfig(conf)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", confPath, err)
	}
	constitution, err := readText(fsys, path.Join(dir, ConstitutionFile))
	if err != nil {
		return nil, err
	}
	prompts, err := readRolePrompts(fsys, path.Join(dir, RolesDir), roles)
	if err != nil {
		return nil, err
	}
	own, err := readArticles(fsys, path.Join(dir, ArticlesDir), false, false)
	if err != nil {
		return nil, err
	}
	for _, a := range own {
		if slices.ContainsFunc(shared, func(s Article) bool { return strings.EqualFold(s.Name, a.Name) }) {
			return nil, fmt.Errorf("%s: a pack may not carry %s, which every pack shares", path.Join(dir, ArticlesDir, a.Name), a.Name)
		}
	}
	articles := append(slices.Clone(shared), own...)
	slices.SortFunc(articles, func(a, b Article) int { return strings.Compare(a.Name, b.Name) })
	return &Pack{name: name, roles: roles, prompts: prompts, constitution: constitution, articles: articles}, nil
}

// readRolePrompts reads the role file of each role, and refuses a role
// without one and a file that is no role's.
func readRolePrompts(fsys fs.FS, dir string, roles []Role) (map[string]string, error) {
	entries, err := fs.ReadDir(fsys, dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("read %s: %w", dir, err)
	}
	for _, e := range entries {
		role, ok := strings.CutSuffix(e.Name(), PromptExt)
		if e.IsDir() || !ok || !slices.ContainsFunc(roles, func(r Role) bool { return r.Name == role }) {
			return nil, fmt.Errorf("%s: no role of the pack's configuration has this role file", path.Join(dir, e.Name()))
		}
	}
	prompts := make(map[string]string, len(roles))
	for _, r := range roles {
		file := path.Join(dir, r.Name+PromptExt)
		if !slices.ContainsFunc(entries, func(e fs.DirEntry) bool { return e.Name() == r.Name+PromptExt }) {
			return nil, fmt.Errorf("%s: role %q has no role file", file, r.Name)
		}
		text, err := readText(fsys, file)
		if err != nil {
			return nil, err
		}
		prompts[r.Name] = text
	}
	return prompts, nil
}

// readArticles reads every article of dir. A pack's own articles are
// optional, the shared ones are not.
func readArticles(fsys fs.FS, dir string, shared, required bool) ([]Article, error) {
	entries, err := fs.ReadDir(fsys, dir)
	if errors.Is(err, fs.ErrNotExist) && !required {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read the articles in %s: %w", dir, err)
	}
	var out []Article
	for _, e := range entries {
		file := path.Join(dir, e.Name())
		if e.IsDir() || !strings.HasSuffix(e.Name(), PromptExt) {
			return nil, fmt.Errorf("%s: an article is a %s file", file, PromptExt)
		}
		text, err := readText(fsys, file)
		if err != nil {
			return nil, err
		}
		out = append(out, Article{Name: e.Name(), Shared: shared, Text: text})
	}
	return out, nil
}

func readText(fsys fs.FS, file string) (string, error) {
	data, err := fs.ReadFile(fsys, file)
	if err != nil {
		return "", fmt.Errorf("read %s: %w", file, err)
	}
	if !utf8.Valid(data) {
		return "", fmt.Errorf("%s is not UTF-8 text", file)
	}
	if strings.TrimSpace(string(data)) == "" {
		return "", fmt.Errorf("%s is empty", file)
	}
	return string(data), nil
}

// Name is the pack's name, the name of its folder.
func (p *Pack) Name() string { return p.name }

// Roles returns the pack's roles in the order of its configuration, the
// order a card goes down them.
func (p *Pack) Roles() []Role {
	out := make([]Role, len(p.roles))
	for i := range p.roles {
		out[i] = p.role(i)
	}
	return out
}

// RoleNames returns the names of the pack's roles in order. The board draws
// one lane per name, and the status line one step per name, in this order.
func (p *Pack) RoleNames() []string {
	out := make([]string, len(p.roles))
	for i, r := range p.roles {
		out[i] = r.Name
	}
	return out
}

// Role returns the role of that name, written as in the configuration.
func (p *Pack) Role(name string) (Role, bool) {
	i := p.index(name)
	if i < 0 {
		return Role{}, false
	}
	return p.role(i), true
}

// Entry returns the role a new card starts with: the role with the master
// worktree.
func (p *Pack) Entry() Role {
	return p.role(slices.IndexFunc(p.roles, func(r Role) bool { return r.Worktree == WorktreeMaster }))
}

// Last returns the last role of the pack, whose handoff ends a card's run
// down the pack.
func (p *Pack) Last() Role {
	return p.role(len(p.roles) - 1)
}

// Next returns the role after the one named, which a handoff goes to. It is
// false for the last role and for a name that is no role of the pack.
func (p *Pack) Next(name string) (Role, bool) {
	i := p.index(name)
	if i < 0 || i == len(p.roles)-1 {
		return Role{}, false
	}
	return p.role(i + 1), true
}

// CopiesBack returns the earlier roles that a handoff of the role named
// sends a merge-only copy to, by its propagation, in the pack's order: none
// for forward-only, the role just before for back-one, and every role
// before for back-all. It is empty for a name that is no role of the pack.
func (p *Pack) CopiesBack(name string) []Role {
	i := p.index(name)
	if i <= 0 {
		return nil
	}
	switch p.roles[i].Propagation {
	case BackOne:
		return []Role{p.role(i - 1)}
	case BackAll:
		return p.Roles()[:i]
	}
	return nil
}

// Author returns the role that writes the change a card's task asks for.
// The roles after it go over what it wrote, and a pack says so where a role
// first sends its commits back: the author is the role just before that
// one. A pack in which no role sends anything back has one writer for all
// that is known, the role a card starts with.
func (p *Pack) Author() Role {
	for i := 1; i < len(p.roles); i++ {
		if p.roles[i].Propagation != ForwardOnly {
			return p.role(i - 1)
		}
	}
	return p.Entry()
}

// RolePrompt returns the role file of the role named, from this pack.
func (p *Pack) RolePrompt(name string) (string, bool) {
	text, ok := p.prompts[name]
	return text, ok
}

// Constitution returns the pack's constitution.prompt.
func (p *Pack) Constitution() string { return p.constitution }

// Articles returns the shared articles and the pack's own, sorted by name
// as one folder of articles lists them.
func (p *Pack) Articles() []Article { return slices.Clone(p.articles) }

// role returns a copy of the i-th role that shares nothing with the pack.
func (p *Pack) role(i int) Role {
	r := p.roles[i]
	r.ExtraArgs = slices.Clone(r.ExtraArgs)
	return r
}

func (p *Pack) index(name string) int {
	return slices.IndexFunc(p.roles, func(r Role) bool { return r.Name == name })
}
