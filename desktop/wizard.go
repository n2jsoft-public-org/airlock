package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/n2jsoft-public-org/airlock/internal/cli"
	"github.com/n2jsoft-public-org/airlock/internal/directdb"
	"github.com/n2jsoft-public-org/airlock/internal/environment"
	"github.com/n2jsoft-public-org/airlock/internal/i18n"
	"github.com/n2jsoft-public-org/airlock/internal/jumphost"
	"github.com/n2jsoft-public-org/airlock/internal/sessions"
	"github.com/n2jsoft-public-org/airlock/internal/ui"
)

// Wizard opens new connections as the TUI's wizard does (internal/ui/jumphost_flow*.go): the same
// discovery, the same rules for sign-in, port and MCP writes, the same saved choices. The window
// walks its steps; each call here is one step's data or its submission.
type Wizard struct {
	term   *terminal
	bridge *bridge
	env    *cli.WizardEnv
	mu     sync.Mutex
}

// errNoStore is the TUI's error when saved-connections.json could not be opened.
var errNoStore = i18n.NewError("ui.direct_review.direct_databases_are_not")

// ready returns the wizard's environment, built at its first use: the config may have changed since
// the app started, and the runner follows it anyway.
func (w *Wizard) ready(ctx context.Context) (*cli.WizardEnv, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.env != nil {
		return w.env, nil
	}
	env, err := cli.NewWizardEnv(ctx, w.term.Run, io.Discard)
	if err != nil {
		return nil, loc(err)
	}
	w.env = env
	return env, nil
}

// reset drops the wizard's environment: the next step builds it again from the changed settings.
func (w *Wizard) reset() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.env = nil
}

// interactive makes the AWS sign-ins of the calls of ctx run in the window's terminal.
func (w *Wizard) interactive(ctx context.Context) context.Context {
	return jumphost.WithInteractive(ctx, w.term.Run)
}

// StartScreen is the wizard's first screen: the saved connections, the Type step's cards.
type StartScreen struct {
	SavedErr          string        `json:"savedErr,omitempty"`
	DefaultProfile    string        `json:"defaultProfile"`
	Saved             []savedRow    `json:"saved"`
	Types             []ui.TypeCard `json:"types"`
	Regions           []ui.Region   `json:"regions"`
	WritesLocked      bool          `json:"writesLocked,omitempty"`
	KeychainAvailable bool          `json:"keychainAvailable,omitempty"`
}

// savedRow is a saved connection (recent_picker.go).
type savedRow struct {
	UpdatedAt      time.Time `json:"updatedAt"`
	Key            string    `json:"key"`
	Type           string    `json:"type"`
	Name           string    `json:"name"`
	Profile        string    `json:"profile,omitempty"`
	Region         string    `json:"region,omitempty"`
	Account        string    `json:"account,omitempty"`
	Host           string    `json:"host,omitempty"`
	Env            string    `json:"env,omitempty"`
	Prod           bool      `json:"prod,omitempty"`
	ProfileMissing bool      `json:"profileMissing,omitempty"`
	TargetMissing  bool      `json:"targetMissing,omitempty"`
	Connected      bool      `json:"connected,omitempty"`
}

// Start returns the wizard's first screen.
func (w *Wizard) Start(ctx context.Context) (StartScreen, error) {
	env, err := w.ready(ctx)
	if err != nil {
		return StartScreen{}, loc(err)
	}
	start := StartScreen{
		Types:             ui.WizardTypes(env.Discovery, env.Databases, env.Docker),
		Regions:           ui.AWSRegions(),
		DefaultProfile:    defaultProfile(),
		WritesLocked:      env.WritesLocked,
		KeychainAvailable: env.Discovery.KeychainAvailable(),
	}
	saved, err := env.Discovery.ListSavedConnections(ctx, "", "")
	if err != nil {
		start.SavedErr = i18n.Localize(err)
	}
	active := w.activeKeys()
	for i := range saved {
		start.Saved = append(start.Saved, w.savedRow(env, &saved[i], active))
	}
	return start, nil
}

// defaultProfile is the profile the TUI preselects: $AWS_PROFILE, else default.
func defaultProfile() string {
	if p := strings.TrimSpace(os.Getenv("AWS_PROFILE")); p != "" {
		return p
	}
	return "default"
}

// activeKeys are the connection keys of the running sessions (activeConnectionKeys).
func (w *Wizard) activeKeys() map[string]bool {
	keys := map[string]bool{}
	w.bridge.mu.Lock()
	defer w.bridge.mu.Unlock()
	for i := range w.bridge.state.sessions {
		if s := &w.bridge.state.sessions[i]; s.Active() {
			keys[s.Key()] = true
		}
	}
	return keys
}

// connectionKey is the key of a session on the target, as sessions.Session.Key makes it.
func connectionKey(profile, region, typ, name string) string {
	return (&sessions.Session{Profile: profile, Region: region, ResourceType: typ, Target: name}).Key()
}

func (w *Wizard) savedRow(env *cli.WizardEnv, c *jumphost.SavedConnection, active map[string]bool) savedRow {
	row := savedRow{
		UpdatedAt: c.Prefs.UpdatedAt, Type: c.Ref.Type, Name: c.Ref.Name, Profile: c.Prefs.Profile,
		Region: c.Ref.Region, Account: c.Ref.Account, ProfileMissing: c.ProfileMissing, TargetMissing: c.TargetMissing,
	}
	row.Key = connectionKey(row.Profile, row.Region, row.Type, row.Name)
	if row.Type == sessions.DirectResourceType {
		row.Key = connectionKey("", "", row.Type, row.Name)
		if env.Databases != nil {
			if db, ok, err := env.Databases.Get(row.Name); err == nil && ok {
				row.Host = db.Host
				e := env.Environments.Lookup(db.Environment)
				row.Env, row.Prod = e.Name, e.Production
			}
		}
	} else {
		e := env.Environments.Match(row.Profile)
		row.Env, row.Prod = e.Name, e.Production
	}
	row.Connected = active[row.Key]
	return row
}

// Forget removes a saved connection (and its remembered password).
func (w *Wizard) Forget(ctx context.Context, account, region, typ, name string) error {
	env, err := w.ready(ctx)
	if err != nil {
		return loc(err)
	}
	return env.Discovery.ForgetConnection(ctx, jumphost.TargetRef{Account: account, Region: region, Type: typ, Name: name})
}

// ProfileRow is a row of the Profile step.
type ProfileRow struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Env         string `json:"env,omitempty"`
	Prod        bool   `json:"prod,omitempty"`
}

// Profiles lists the AWS profiles of the AWS config files.
func (w *Wizard) Profiles(ctx context.Context) ([]ProfileRow, error) {
	env, err := w.ready(ctx)
	if err != nil {
		return nil, loc(err)
	}
	list, err := env.Discovery.ListAWSProfileSummaries(ctx)
	if err != nil {
		return nil, loc(err)
	}
	rows := make([]ProfileRow, 0, len(list))
	for _, p := range list {
		e := env.Environments.Match(p.Name)
		rows = append(rows, ProfileRow{Name: p.Name, Description: p.Description, Env: e.Name, Prod: e.Production})
	}
	return rows, nil
}

// Region returns the region of profile when none is chosen: AWS_REGION, the profile's, the config's.
func (w *Wizard) Region(ctx context.Context, profile string) (string, error) {
	env, err := w.ready(ctx)
	if err != nil {
		return "", loc(err)
	}
	return env.Discovery.ResolveRegion(ctx, profile), nil
}

// TargetRow is a row of the Target step; Engine, CacheAuth and IAMAuth come back with the pick.
type TargetRow struct {
	Type        string `json:"type"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Engine      string `json:"engine,omitempty"`
	CacheAuth   string `json:"cacheAuth,omitempty"`
	IAMAuth     bool   `json:"iamAuth,omitempty"`
	Connected   bool   `json:"connected,omitempty"`
}

func (w *Wizard) targetRows(list []jumphost.ResourceSummary, typ, profile, region string) []TargetRow {
	active := w.activeKeys()
	rows := make([]TargetRow, 0, len(list))
	for _, r := range list {
		t := r.Type
		if t == "" {
			t = typ
		}
		rows = append(rows, TargetRow{
			Type: t, Name: r.Name, Description: r.Description, Engine: r.Engine, CacheAuth: r.CacheAuth,
			IAMAuth: r.IAMAuth, Connected: active[connectionKey(profile, region, t, r.Name)],
		})
	}
	return rows
}

// Targets lists the targets of typ in profile and region; an expired AWS sign-in runs in the window.
func (w *Wizard) Targets(ctx context.Context, typ, profile, region string) ([]TargetRow, error) {
	env, err := w.ready(ctx)
	if err != nil {
		return nil, loc(err)
	}
	opts := jumphost.Options{ResourceType: typ, AwsProfile: profile, AwsRegion: region}
	list, err := env.Discovery.ListResourceSummaries(w.interactive(ctx), &opts)
	if err != nil {
		return nil, errors.New(i18n.Localize(err))
	}
	if len(list) == 0 {
		return nil, errors.New(i18n.Format("ui.jumphost_flow.no_targets_found_in", typ, region))
	}
	return w.targetRows(list, typ, profile, region), nil
}

// SearchResult is the outcome of a search of every type.
type SearchResult struct {
	Region   string      `json:"region"`
	Failures string      `json:"failures,omitempty"`
	Targets  []TargetRow `json:"targets"`
}

// Search lists the targets of every type in profile and region.
func (w *Wizard) Search(ctx context.Context, profile, region string) (SearchResult, error) {
	env, err := w.ready(ctx)
	if err != nil {
		return SearchResult{}, loc(err)
	}
	opts := jumphost.Options{AwsProfile: profile, AwsRegion: region}
	list, failures, err := env.Discovery.SearchResources(w.interactive(ctx), &opts)
	if err != nil {
		return SearchResult{}, errors.New(i18n.Localize(err))
	}
	var failed []string
	for _, typ := range []string{"rds", "eks", "elasticache", "dynamodb", "s3", "logs"} {
		if ferr, ok := failures[typ]; ok {
			failed = append(failed, strings.ToUpper(typ)+": "+i18n.Localize(ferr))
		}
	}
	result := SearchResult{Region: opts.AwsRegion, Failures: strings.Join(failed, " · ")}
	if len(list) == 0 {
		if result.Failures != "" {
			return SearchResult{}, errors.New(result.Failures)
		}
		return SearchResult{}, errors.New(i18n.Format("ui.wizard.no_targets_in", opts.AwsRegion))
	}
	result.Targets = w.targetRows(list, "", profile, opts.AwsRegion)
	return result, nil
}

// Find looks a saved AWS connection up again in profile: its facts, or why it cannot be opened
// (gone, or saved for another account than the profile's).
func (w *Wizard) Find(ctx context.Context, typ, name, profile, region, account string) (TargetRow, error) {
	env, err := w.ready(ctx)
	if err != nil {
		return TargetRow{}, loc(err)
	}
	opts := jumphost.Options{ResourceType: typ, Name: name, AwsProfile: profile, AwsRegion: region}
	r, err := env.Discovery.FindResource(w.interactive(ctx), &opts, account)
	if err != nil {
		return TargetRow{}, errors.New(i18n.Localize(err))
	}
	rows := w.targetRows([]jumphost.ResourceSummary{r}, typ, profile, region)
	return rows[0], nil
}

// target is the target the review is about, as the window picked it.
type target struct {
	Type      string `json:"type"`
	Name      string `json:"name"`
	Profile   string `json:"profile"`
	Region    string `json:"region"`
	Engine    string `json:"engine"`
	CacheAuth string `json:"cacheAuth"`
	IAMAuth   bool   `json:"iamAuth"`
}

func (t *target) options() jumphost.Options {
	return jumphost.Options{ResourceType: t.Type, Name: t.Name, AwsProfile: t.Profile, AwsRegion: t.Region}
}

// mcpApplies is the TUI's rule: an MCP server is started for the target.
func (t *target) mcpApplies() bool {
	if t.Type == "elasticache" {
		return jumphost.CacheEngineSupported(t.Engine)
	}
	return true
}

// writesApply reports whether the review offers MCP writes: eks and logs are read-only.
func (t *target) writesApply() bool {
	return t.mcpApplies() && t.Type != "eks" && t.Type != "logs"
}

// signInMethods are the TUI's sign-in methods of the target, the default first.
func (t *target) signInMethods() []string {
	if t.Type == "elasticache" {
		if !t.mcpApplies() {
			return nil
		}
		switch t.CacheAuth {
		case jumphost.CacheAuthRBAC:
			return []string{jumphost.SignInIAM, jumphost.SignInPassword, jumphost.SignInSecret}
		case jumphost.CacheAuthToken:
			return []string{jumphost.SignInPassword, jumphost.SignInSecret}
		default:
			return nil
		}
	}
	var methods []string
	if t.Type == "rds" && t.IAMAuth {
		methods = append(methods, jumphost.SignInIAM)
	}
	if t.Type == "rds" && jumphost.MCPEngineSupported(t.Engine) {
		if strings.HasPrefix(t.Engine, "sqlserver") {
			methods = append(methods, jumphost.SignInAuto)
		}
		methods = append(methods, jumphost.SignInPassword, jumphost.SignInSecret)
	}
	return methods
}

// TargetReview is the review of an AWS target, filled from its saved choices.
type TargetReview struct {
	Method     string   `json:"method,omitempty"`
	User       string   `json:"user,omitempty"`
	SecretARN  string   `json:"secretArn,omitempty"`
	SecretName string   `json:"secretName,omitempty"`
	Methods    []method `json:"methods"`
	Users      []string `json:"users,omitempty"`
	Port       int      `json:"port,omitempty"`
	// PasswordSaved tells that the keychain holds the password of User: left empty, it is used.
	PasswordSaved bool `json:"passwordSaved,omitempty"`
	Remember      bool `json:"remember,omitempty"`
	Writes        bool `json:"writes,omitempty"`
	WritesApply   bool `json:"writesApply,omitempty"`
	WritesLocked  bool `json:"writesLocked,omitempty"`
	// MCPOff: mcp.enabled is false, the review shows no MCP row.
	MCPOff            bool `json:"mcpOff,omitempty"`
	APIOnly           bool `json:"apiOnly,omitempty"`
	KeychainAvailable bool `json:"keychainAvailable,omitempty"`
}

// method is a sign-in method and its fields (signInFields).
type method struct {
	Name   string   `json:"name"`
	Label  string   `json:"label"`
	Fields []string `json:"fields"`
}

var methodLabels = map[string]string{
	jumphost.SignInIAM:      "ui.signin.iam",
	jumphost.SignInPassword: "ui.signin.password",
	jumphost.SignInSecret:   "ui.signin.secret",
	jumphost.SignInAuto:     "ui.signin.auto",
}

func methodFields(name string, keychain bool) []string {
	switch name {
	case jumphost.SignInIAM:
		return []string{"user"}
	case jumphost.SignInPassword:
		if keychain {
			return []string{"user", "password", "remember"}
		}
		return []string{"user", "password"}
	case jumphost.SignInSecret:
		return []string{"secret", "user"}
	default:
		return nil
	}
}

// Review prepares the review of an AWS target (loadDefaultPortCmd, applySavedSignIn): its port,
// the saved user, method, secret and writes, the remembered password.
func (w *Wizard) Review(ctx context.Context, t *target) (TargetReview, error) {
	env, err := w.ready(ctx)
	if err != nil {
		return TargetReview{}, loc(err)
	}
	ctx = w.interactive(ctx)
	d := env.Discovery
	r := TargetReview{
		WritesApply: t.writesApply(), WritesLocked: env.WritesLocked, MCPOff: env.MCPDisabled, APIOnly: jumphost.APIOnly(t.Type),
		KeychainAvailable: d.KeychainAvailable(),
	}
	opts := t.options()
	if !r.APIOnly {
		if r.Port, err = d.ResolveDefaultLocalPort(ctx, opts); err != nil {
			return TargetReview{}, errors.New(i18n.Localize(err))
		}
	}
	prefs, saved := d.LoadConnectionPrefs(ctx, opts)
	if saved && prefs.LocalPort > 0 && d.CheckLocalPort(prefs.LocalPort) == nil {
		r.Port = prefs.LocalPort
	}
	r.User = prefs.DBUser
	if t.Type == "rds" {
		r.User = d.ResolveDBUser(t.Engine, r.User)
	}
	r.Writes = !env.WritesLocked && saved && prefs.MCPAllowWrites
	for _, name := range t.signInMethods() {
		r.Methods = append(r.Methods, method{Name: name, Label: i18n.T(methodLabels[name]), Fields: methodFields(name, r.KeychainAvailable)})
	}
	if len(r.Methods) > 0 {
		r.Method = r.Methods[0].Name
		if saved && slices.ContainsFunc(r.Methods, func(m method) bool { return m.Name == prefs.SignInMethod() }) {
			r.Method = prefs.SignInMethod()
		}
	}
	switch r.Method {
	case jumphost.SignInPassword:
		r.Remember = saved && prefs.PasswordInKeychain && r.KeychainAvailable
		if r.Remember {
			keyOpts := opts
			keyOpts.DBUser = r.User
			_, r.PasswordSaved = d.LoadKeychainPassword(ctx, keyOpts)
		}
	case jumphost.SignInSecret:
		if arn := prefs.DBSecretARN; arn != "" {
			r.SecretARN, r.SecretName = arn, jumphost.SecretDisplayName(arn)
		}
	default:
	}
	if t.Type == "elasticache" && t.CacheAuth == jumphost.CacheAuthRBAC {
		// Suggestions only: a failure leaves the field to type.
		if users, err := d.ListCacheIAMUsers(ctx, &opts); err == nil {
			r.Users = users
			if len(users) == 1 && r.User == "" {
				r.User = users[0]
			}
		}
	}
	return r, nil
}

// SecretRow is a row of the secret picker.
type SecretRow struct {
	ARN         string `json:"arn"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Linked      bool   `json:"linked,omitempty"`
}

// Secrets lists the secrets that may hold the target's password, linked ones first.
func (w *Wizard) Secrets(ctx context.Context, t *target) ([]SecretRow, error) {
	env, err := w.ready(ctx)
	if err != nil {
		return nil, loc(err)
	}
	list, err := env.Discovery.ListDBSecrets(w.interactive(ctx), new(t.options()))
	if err != nil {
		return nil, errors.New(i18n.Localize(err))
	}
	rows := make([]SecretRow, 0, len(list))
	for _, s := range list {
		rows = append(rows, SecretRow{ARN: s.ARN, Name: s.Name, Description: s.Description, Linked: s.Linked})
	}
	return rows, nil
}

// openForm is the review the window submits.
type openForm struct {
	Port       string `json:"port"`
	Method     string `json:"method"`
	User       string `json:"user"`
	Password   string `json:"password"`
	SecretARN  string `json:"secretArn"`
	ProjectDir string `json:"projectDir"`
	Target     target `json:"target"`
	Remember   bool   `json:"remember"`
	Writes     bool   `json:"writes"`
}

// fieldError names the review field a submission failed on.
type fieldError struct {
	Field   string
	Message string
}

func (e *fieldError) Error() string { return e.Message }

// MarshalJSON gives the window the field to point at, as the cause of the failed call.
func (e *fieldError) MarshalJSON() ([]byte, error) {
	return json.Marshal(map[string]string{"field": e.Field, "message": e.Message})
}

// Open checks the review of an AWS target as submitReview does, saves its choices and opens it.
func (w *Wizard) Open(ctx context.Context, f *openForm) (sessions.ID, error) {
	env, err := w.ready(ctx)
	if err != nil {
		return 0, loc(err)
	}
	ictx := w.interactive(ctx)
	d := env.Discovery
	t := f.Target
	opts := t.options()
	opts.ProjectDir = strings.TrimSpace(f.ProjectDir)
	if !jumphost.APIOnly(t.Type) {
		port, perr := strconv.Atoi(strings.TrimSpace(f.Port))
		if perr != nil || port <= 0 {
			return 0, &fieldError{Field: "port", Message: i18n.T("ui.jumphost_flow.port_must_be_positive")}
		}
		if cerr := d.CheckLocalPort(port); cerr != nil {
			return 0, &fieldError{Field: "port", Message: i18n.Localize(cerr)}
		}
		opts.LocalPortNumber = port
	}
	if methods := t.signInMethods(); len(methods) > 0 {
		if err := w.applySignIn(ictx, env, &t, methods, f, &opts); err != nil {
			return 0, loc(err)
		}
	}
	if t.writesApply() {
		opts.MCPAllowWrites = f.Writes && !env.WritesLocked
	}
	return w.open(ctx, env, &opts)
}

// applySignIn checks the sign-in fields and copies them to opts (jumphost_flow_signin.go applySignIn).
// A password left empty while the keychain holds one is read from the keychain.
func (w *Wizard) applySignIn(ctx context.Context, env *cli.WizardEnv, t *target, methods []string, f *openForm, opts *jumphost.Options) error {
	if !slices.Contains(methods, f.Method) {
		f.Method = methods[0]
	}
	if slices.Contains(methods, jumphost.SignInPassword) || slices.Contains(methods, jumphost.SignInSecret) {
		opts.SignIn = f.Method
	}
	user := strings.TrimSpace(f.User)
	if strings.ContainsAny(user, " \t") {
		return &fieldError{Field: "user", Message: i18n.T("ui.jumphost_flow_signin.database_user_must_not")}
	}
	d := env.Discovery
	switch f.Method {
	case jumphost.SignInIAM:
		resolved := user
		if t.Type == "rds" {
			resolved = d.ResolveDBUser(t.Engine, user)
		}
		if resolved == "" {
			if t.Type == "elasticache" {
				return &fieldError{Field: "user", Message: i18n.T("ui.jumphost_flow_signin.enter_rbac_user_signing")}
			}
			return &fieldError{Field: "user", Message: i18n.T("ui.jumphost_flow_signin.enter_database_user_signing")}
		}
		opts.DBUser = resolved
	case jumphost.SignInPassword:
		if user == "" && t.Type != "elasticache" {
			return &fieldError{Field: "user", Message: i18n.T("ui.jumphost_flow_signin.enter_database_user_signing_2")}
		}
		password := f.Password
		if password == "" {
			keyOpts := *opts
			keyOpts.DBUser = user
			password, _ = d.LoadKeychainPassword(ctx, keyOpts)
		}
		if password == "" {
			return &fieldError{Field: "password", Message: i18n.T("ui.jumphost_flow_signin.enter_database_password_or")}
		}
		opts.DBUser, opts.DBPassword = user, password
		opts.RememberPassword = f.Remember && d.KeychainAvailable()
	case jumphost.SignInSecret:
		if f.SecretARN == "" {
			return &fieldError{Field: "secret", Message: i18n.T("ui.jumphost_flow_signin.pick_secret_holding_password")}
		}
		opts.DBUser, opts.DBSecretARN = user, f.SecretARN
	default:
		opts.DBUser = ""
	}
	return nil
}

// open saves the choices of opts (connectReviewed) and opens it on the daemon; the session's AWS
// sign-ins run in the window. It returns once the session is prepared.
func (w *Wizard) open(ctx context.Context, env *cli.WizardEnv, opts *jumphost.Options) (sessions.ID, error) {
	if opts.ResourceType == "logs" {
		opts.MCPAllowWrites = false
	}
	var warning string
	if err := env.Discovery.SaveConnectionPrefs(w.interactive(ctx), *opts); errors.Is(err, jumphost.ErrKeychain) {
		warning = i18n.Localize(err)
	}
	client := w.bridge.connected()
	if client == nil {
		return 0, errNoDaemon
	}
	return client.Open(ctx, sessions.OpenRequest{Options: *opts, Warning: warning, Interactive: w.term.Run})
}

// DirectRow is a direct database (direct_list.go).
type DirectRow struct {
	Name string `json:"name"`
	Env  string `json:"env,omitempty"`
	directdb.Database
	Prod      bool `json:"prod,omitempty"`
	Connected bool `json:"connected,omitempty"`
}

// Directs lists the direct databases.
func (w *Wizard) Directs(ctx context.Context) ([]DirectRow, error) {
	env, err := w.ready(ctx)
	if err != nil {
		return nil, loc(err)
	}
	if env.Databases == nil {
		return nil, errNoStore
	}
	list, err := env.Databases.List()
	if err != nil {
		return nil, loc(err)
	}
	active := w.activeKeys()
	rows := make([]DirectRow, 0, len(list))
	for _, db := range list {
		e := env.Environments.Lookup(db.Environment)
		rows = append(rows, DirectRow{
			Database: db, Name: db.Name, Env: e.Name, Prod: e.Production,
			Connected: active[connectionKey("", "", sessions.DirectResourceType, db.Name)],
		})
	}
	return rows, nil
}

// directForm is the direct database form (direct_form.go); Port is typed, empty for the default.
type directForm struct {
	PreviousName string `json:"previousName"`
	Name         string `json:"name"`
	Engine       string `json:"engine"`
	Host         string `json:"host"`
	Port         string `json:"port"`
	Database     string `json:"database"`
	User         string `json:"user"`
	TLS          string `json:"tls"`
	Environment  string `json:"environment"`
}

// DirectFormOptions are the choices of the form's cycling fields: engines, TLS modes, environments.
type DirectFormOptions struct {
	DefaultPorts map[string]int `json:"defaultPorts"`
	Engines      []string       `json:"engines"`
	TLS          []string       `json:"tls"`
	Environments []string       `json:"environments"`
}

// DirectOptions returns the choices of the form's cycling fields.
func (w *Wizard) DirectOptions(ctx context.Context) (DirectFormOptions, error) {
	env, err := w.ready(ctx)
	if err != nil {
		return DirectFormOptions{}, loc(err)
	}
	o := DirectFormOptions{
		Engines:      []string{string(directdb.EnginePostgres), string(directdb.EngineSQLServer), string(directdb.EngineMySQL), string(directdb.EngineMariaDB)},
		TLS:          []string{"", string(directdb.TLSRequire), string(directdb.TLSVerify), string(directdb.TLSDisable)},
		DefaultPorts: map[string]int{},
	}
	for _, e := range o.Engines {
		o.DefaultPorts[e] = directdb.DefaultPort(directdb.Engine(e))
	}
	o.Environments = append([]string{"", environment.ProductionAlias}, env.Environments.Names()[1:]...)
	return o, nil
}

// SaveDirect adds or edits a direct database (saveDirectCmd); a changed connection forgets the
// choices saved for the previous one.
func (w *Wizard) SaveDirect(ctx context.Context, f *directForm) error {
	env, err := w.ready(ctx)
	if err != nil {
		return loc(err)
	}
	if env.Databases == nil {
		return errNoStore
	}
	db := directdb.Database{
		Name: strings.TrimSpace(f.Name), Engine: directdb.Engine(f.Engine), Host: strings.TrimSpace(f.Host),
		Database: strings.TrimSpace(f.Database), User: strings.TrimSpace(f.User), TLS: directdb.TLSMode(f.TLS),
		Environment: f.Environment,
	}
	if p := strings.TrimSpace(f.Port); p != "" {
		port, perr := strconv.Atoi(p)
		if perr != nil {
			return &fieldError{Field: "port", Message: i18n.T("ui.direct_form.must_be_number")}
		}
		db.Port = port
	}
	if e := env.Environments.Lookup(db.Environment); e.Production {
		db.Environment = environment.ProductionAlias
	}
	db.Normalize()
	if err := db.Validate(); err != nil {
		if fe, ok := errors.AsType[*directdb.FieldError](err); ok {
			return &fieldError{Field: fe.Field, Message: i18n.Localize(err)}
		}
		return loc(err)
	}
	previous := strings.TrimSpace(f.PreviousName)
	if previous != "" {
		if old, ok, gerr := env.Databases.Get(previous); gerr == nil && ok && directdb.ConnectionChanged(&old, &db) {
			if ferr := env.Discovery.ForgetConnection(ctx, jumphost.DirectTargetRef(previous)); ferr != nil {
				return ferr
			}
		}
	}
	if err := env.Databases.Put(previous, db); err != nil {
		if errors.Is(err, directdb.ErrExists) {
			return &fieldError{Field: "name", Message: i18n.Localize(err)}
		}
		return loc(err)
	}
	return nil
}

// DeleteDirect forgets a direct database's saved choices, then deletes it.
func (w *Wizard) DeleteDirect(ctx context.Context, name string) error {
	env, err := w.ready(ctx)
	if err != nil {
		return loc(err)
	}
	if env.Databases == nil {
		return errNoStore
	}
	if err := env.Discovery.ForgetConnection(ctx, jumphost.DirectTargetRef(name)); err != nil {
		return loc(err)
	}
	return env.Databases.Delete(name)
}

// directDefinition reads direct database name again (jumphostWizardModel.directDefinition).
func directDefinition(env *cli.WizardEnv, name string) (directdb.Database, error) {
	if env.Databases == nil {
		return directdb.Database{}, errNoStore
	}
	db, found, err := env.Databases.Get(name)
	switch {
	case err != nil:
		return directdb.Database{}, loc(err)
	case !found:
		return directdb.Database{}, errors.New(i18n.Localize(directdb.NotFoundError(name)))
	}
	return db, nil
}

// DirectReviewForm is the review of a direct database (direct_review.go).
type DirectReviewForm struct {
	User          string `json:"user"`
	Warning       string `json:"warning,omitempty"`
	PasswordSaved bool   `json:"passwordSaved,omitempty"`
	Remember      bool   `json:"remember,omitempty"`
	Writes        bool   `json:"writes,omitempty"`
	WritesLocked  bool   `json:"writesLocked,omitempty"`
	// MCPOff: mcp.enabled is false, the review shows no MCP row.
	MCPOff            bool `json:"mcpOff,omitempty"`
	KeychainAvailable bool `json:"keychainAvailable,omitempty"`
}

func directOpts(name, user string) jumphost.Options {
	return jumphost.Options{ResourceType: sessions.DirectResourceType, Name: name, DBUser: user}
}

// DirectReview prepares the review of direct database name from its saved choices.
func (w *Wizard) DirectReview(ctx context.Context, name string) (DirectReviewForm, error) {
	env, err := w.ready(ctx)
	if err != nil {
		return DirectReviewForm{}, loc(err)
	}
	db, err := directDefinition(env, name)
	if err != nil {
		return DirectReviewForm{}, loc(err)
	}
	d := env.Discovery
	r := DirectReviewForm{User: db.User, WritesLocked: env.WritesLocked, MCPOff: env.MCPDisabled, KeychainAvailable: d.KeychainAvailable()}
	opts := directOpts(name, db.User)
	prefs, saved := d.LoadConnectionPrefs(ctx, opts)
	r.Writes = !env.WritesLocked && saved && prefs.MCPAllowWrites
	r.Remember = saved && prefs.PasswordInKeychain && r.KeychainAvailable
	if r.Remember {
		_, r.PasswordSaved = d.LoadKeychainPassword(ctx, opts)
	}
	r.Warning = jumphost.DirectReadOnlyWarning(&db)
	return r, nil
}

// directOpen is the submitted review of a direct database or a Docker container.
type directOpen struct {
	Name       string `json:"name"`
	Password   string `json:"password"`
	ProjectDir string `json:"projectDir"`
	Remember   bool   `json:"remember"`
	Writes     bool   `json:"writes"`
}

// OpenDirect opens direct database name: its password is required, typed or remembered.
func (w *Wizard) OpenDirect(ctx context.Context, f *directOpen) (sessions.ID, error) {
	env, err := w.ready(ctx)
	if err != nil {
		return 0, loc(err)
	}
	db, err := directDefinition(env, f.Name)
	if err != nil {
		return 0, loc(err)
	}
	opts := directOpts(f.Name, db.User)
	password := f.Password
	if password == "" {
		password, _ = env.Discovery.LoadKeychainPassword(ctx, opts)
	}
	if password == "" {
		return 0, &fieldError{Field: "password", Message: i18n.Format("ui.review.enter_password_of", db.User)}
	}
	opts.SignIn, opts.DBPassword = jumphost.SignInPassword, password
	opts.RememberPassword = f.Remember && env.Discovery.KeychainAvailable()
	opts.MCPAllowWrites = f.Writes && !env.WritesLocked
	opts.ProjectDir = strings.TrimSpace(f.ProjectDir)
	return w.open(ctx, env, &opts)
}

// DockerRow is a local Docker database or cache (docker_list.go).
type DockerRow struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Problem     string `json:"problem,omitempty"`
	User        string `json:"user,omitempty"`
	// PasswordKnown tells that the container's environment gives its password: left empty, it is used.
	PasswordKnown bool `json:"passwordKnown,omitempty"`
	Trust         bool `json:"trust,omitempty"`
	Cache         bool `json:"cache,omitempty"`
	Connected     bool `json:"connected,omitempty"`
}

// Dockers lists the local Docker databases and caches of the enabled modules, with whether MCP
// writes are locked and whether MCP is off (mcp.enabled false).
func (w *Wizard) Dockers(ctx context.Context) (rows []DockerRow, writesLocked, mcpOff bool, err error) {
	env, err := w.ready(ctx)
	if err != nil {
		return nil, false, false, loc(err)
	}
	if env.Docker == nil {
		return nil, false, false, nil
	}
	list, err := env.Docker.List(ctx)
	if err != nil {
		return nil, false, false, errors.New(i18n.Localize(err))
	}
	active := w.activeKeys()
	rows = make([]DockerRow, 0, len(list))
	for i := range list {
		c := &list[i]
		typ := sessions.DockerResourceType
		if c.Cache() {
			typ = sessions.DockerCacheResourceType
		}
		if env.Discovery.ModuleDisabled(typ) {
			continue
		}
		rows = append(rows, DockerRow{
			Name: c.Name, Description: c.Description(), Problem: c.Problem, User: c.User,
			PasswordKnown: c.Password != "", Trust: c.Trust, Cache: c.Cache(),
			Connected: active[connectionKey("", "", typ, c.Name)],
		})
	}
	return rows, env.WritesLocked, env.MCPDisabled, nil
}

// OpenDocker opens Docker container name: a password left empty is the container's own; it may only
// stay empty when the container trusts local connections.
func (w *Wizard) OpenDocker(ctx context.Context, f *directOpen) (sessions.ID, error) {
	env, err := w.ready(ctx)
	if err != nil {
		return 0, loc(err)
	}
	if env.Docker == nil {
		return 0, i18n.NewError("desktop.docker.unavailable")
	}
	c, found, err := env.Docker.Get(ctx, f.Name)
	switch {
	case err != nil:
		return 0, errors.New(i18n.Localize(err))
	case !found:
		return 0, errors.New(i18n.Format("desktop.docker.gone", f.Name))
	}
	password := f.Password
	if password == "" {
		password = c.Password
	}
	if password == "" && !c.Trust {
		return 0, &fieldError{Field: "password", Message: i18n.Format("ui.review.enter_password_of", c.User)}
	}
	opts := jumphost.Options{
		ResourceType: sessions.DockerResourceType, Name: c.Name, DBUser: c.User, SignIn: jumphost.SignInPassword,
		DBPassword: password, MCPAllowWrites: f.Writes && !env.WritesLocked, ProjectDir: strings.TrimSpace(f.ProjectDir),
	}
	return w.open(ctx, env, &opts)
}
