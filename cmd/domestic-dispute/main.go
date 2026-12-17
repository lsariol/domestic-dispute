// Command domestic-dispute runs the Domestic Dispute game server or one operator command.
package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/lsariol/blackboxlog"

	"github.com/lsariol/domestic-dispute/internal/questions"
	"github.com/lsariol/domestic-dispute/internal/server"
	"github.com/lsariol/domestic-dispute/internal/store"
)

// command is one entry of the command table; help comes from it.
type command struct {
	name, summary, usage, example string
	run                           func(args []string) int
}

var commands []command

func init() {
	commands = []command{
		{"serve", "Run the game server (what the compose file starts)", "domestic-dispute serve", "domestic-dispute serve", runServe},
		{"check", "Check the question files and print counts, never their content", "domestic-dispute check", "docker exec domestic-dispute /domestic-dispute check", runCheck},
		{"health", "Exit 0 if the server answers its health check", "domestic-dispute health", "docker exec domestic-dispute /domestic-dispute health", runHealth},
		{"version", "Print the version", "domestic-dispute version", "domestic-dispute version", runVersion},
		{"help", "Show commands, or one command's usage", "domestic-dispute help [command]", "domestic-dispute help check", runHelp},
	}
}

func main() {
	args := os.Args[1:]
	if len(args) == 0 {
		os.Exit(runHelp(nil))
	}
	for _, c := range commands {
		if c.name == args[0] {
			os.Exit(c.run(args[1:]))
		}
	}
	fmt.Fprintf(os.Stderr, "! Unknown command %q. Run \"domestic-dispute help\" to list the commands.\n", args[0])
	os.Exit(1)
}

func runHelp(args []string) int {
	if len(args) > 0 {
		for _, c := range commands {
			if c.name == args[0] {
				fmt.Printf("%s\n\nUsage:\n  %s\n\nExample:\n  %s\n", c.summary, c.usage, c.example)
				return 0
			}
		}
		fmt.Fprintf(os.Stderr, "! Unknown command %q.\nUsage: domestic-dispute help [command]\n", args[0])
		return 1
	}
	fmt.Print("Usage: domestic-dispute <command>\n\nCommands:\n")
	for _, c := range commands {
		fmt.Printf("  %-9s %s\n", c.name, c.summary)
	}
	return 0
}

func runVersion(args []string) int {
	fmt.Println(version())
	return 0
}

func noArgs(name string, args []string) bool {
	if len(args) > 0 {
		fmt.Fprintf(os.Stderr, "! %s takes no arguments.\nUsage: domestic-dispute %s\n", name, name)
		return false
	}
	return true
}

// runServe runs the server until SIGINT or SIGTERM (docker stop).
func runServe(args []string) int {
	if !noArgs("serve", args) {
		return 1
	}
	log := blackboxlog.New(blackboxlog.Options{})
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	bank, rep, err := loadQuestions()
	if err != nil {
		log.Error("questions not loaded", "component", "questions", "err", err)
		return 1
	}
	for _, w := range rep.Warnings {
		log.Warn("question files", "component", "questions", "warning", w)
	}
	log.Info("questions loaded", "component", "questions", "playable", rep.Included,
		"main_game", rep.ByMode[questions.MainGame], "fast_money", rep.ByMode[questions.FastMoney],
		"sudden_death", rep.ByMode[questions.SuddenDeath], "aliases", rep.AliasWordings, "clarifications", rep.AliasClarify)

	dir := dataDir()
	if err := os.MkdirAll(dir, 0o750); err != nil {
		log.Error("data folder unusable", "component", "store", "err", fmt.Errorf("store: %w; check DOMESTIC_DISPUTE_DATA_DIR is writable", err))
		return 1
	}
	db, err := store.Open(ctx, filepath.Join(dir, "domestic-dispute.db"))
	if err != nil {
		log.Error("database not opened", "component", "store", "err", err)
		return 1
	}
	defer func() {
		if err := db.Close(); err != nil {
			log.Error("database not closed", "component", "store", "err", err)
		}
	}()

	requests, err := requestSettings()
	if err != nil {
		log.Error("server not started", "component", "http", "err", err)
		return 1
	}
	srv, err := server.New(ctx, server.Options{Log: log, Store: db, Bank: bank, Version: version(), ClientIP: os.Getenv("DOMESTIC_DISPUTE_CLIENT_IP_HEADER"), Theme: os.Getenv("DOMESTIC_DISPUTE_THEME"), Requests: requests})
	if err != nil {
		log.Error("server not started", "component", "http", "err", err)
		return 1
	}
	go srv.Janitor(ctx)
	hs := &http.Server{Addr: addr(), Handler: srv.Handler(), ReadHeaderTimeout: 10 * time.Second}
	errc := make(chan error, 1)
	go func() { errc <- hs.ListenAndServe() }()
	log.Info("server started", "component", "http", "addr", hs.Addr, "theme", cmp.Or(os.Getenv("DOMESTIC_DISPUTE_THEME"), "classic"))

	select {
	case err := <-errc:
		log.Error("server stopped", "component", "http", "err", fmt.Errorf("http: %w", err))
		return 1
	case <-ctx.Done():
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	srv.Close()
	if err := hs.Shutdown(shutdown); err != nil {
		log.Error("shutdown failed", "component", "http", "err", fmt.Errorf("http: %w", err))
		return 1
	}
	log.Info("server stopped", "component", "http")
	return 0
}

// runCheck loads the question files the server would and prints counts.
func runCheck(args []string) int {
	if !noArgs("check", args) {
		return 1
	}
	bank, rep, err := loadQuestions()
	if err != nil {
		fmt.Fprintf(os.Stderr, "✗ %v\n", err)
		return 1
	}
	fmt.Printf("Folder:            %s\n", questionsDir())
	fmt.Printf("Catalogue:         %d questions\n", rep.Catalogue)
	fmt.Printf("Playable:          %d questions, %d answers\n", rep.Included, rep.Answers)
	fmt.Printf("Main game:         %d\n", rep.ByMode[questions.MainGame])
	fmt.Printf("Fast Money:        %d\n", rep.ByMode[questions.FastMoney])
	fmt.Printf("Sudden death:      %d\n", rep.ByMode[questions.SuddenDeath])
	fmt.Printf("Most answers:      %d on one board\n", rep.MaxAnswers)
	fmt.Printf("Answer metadata:   %d questions, %d answers, %d aliases, %d clarifications\n", rep.AliasQuestion, rep.AliasAnswers, rep.AliasWordings, rep.AliasClarify)
	cats := map[string]int{}
	for _, q := range bank.All() {
		cats[q.Category]++
	}
	names := make([]string, 0, len(cats))
	for c := range cats {
		names = append(names, c)
	}
	sort.Strings(names)
	fmt.Printf("Categories:        %d\n", len(names))
	for _, c := range names {
		fmt.Printf("  %-24s %d\n", c, cats[c])
	}
	for _, w := range rep.Warnings {
		fmt.Fprintf(os.Stderr, "! %s\n", w)
	}
	problems := len(rep.Warnings)
	if rep.ByMode[questions.MainGame] < 5 {
		fmt.Fprintf(os.Stderr, "! Fewer than 5 main-game questions: add main_game to more questions' game_modes in %s.\n", questions.QuestionMetaFile)
		problems++
	}
	if rep.ByMode[questions.FastMoney] < 5 {
		fmt.Fprintf(os.Stderr, "! Fewer than 5 Fast Money questions, so Fast Money will be skipped: add fast_money to more questions' game_modes in %s.\n", questions.QuestionMetaFile)
		problems++
	}
	if problems > 0 {
		fmt.Fprintln(os.Stderr, "✗ The question files aren't ready: fix the problems above and run domestic-dispute check again.")
		return 1
	}
	fmt.Fprintln(os.Stderr, "✓ The question files are ready.")
	return 0
}

// runHealth asks the server in this container; the compose healthcheck runs it.
func runHealth(args []string) int {
	client := http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get("http://localhost:" + strings.TrimPrefix(addr(), ":") + "/healthz")
	if err != nil {
		fmt.Fprintf(os.Stderr, "✗ health: %v\n", err)
		return 1
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		fmt.Fprintf(os.Stderr, "✗ health: the server answered %s\n", resp.Status)
		return 1
	}
	return 0
}

// loadQuestions reads DOMESTIC_DISPUTE_QUESTIONS, or the built-in demo set when it's "demo".
func loadQuestions() (*questions.Bank, questions.Report, error) {
	dir := questionsDir()
	if dir == "demo" {
		return questions.Demo()
	}
	if _, err := os.Stat(dir); errors.Is(err, os.ErrNotExist) {
		return nil, questions.Report{}, fmt.Errorf("questions: folder %s doesn't exist; set DOMESTIC_DISPUTE_QUESTIONS, or DOMESTIC_DISPUTE_QUESTIONS=demo for made-up questions", dir)
	}
	return questions.Load(dir)
}

func questionsDir() string {
	if d := os.Getenv("DOMESTIC_DISPUTE_QUESTIONS"); d != "" {
		return d
	}
	return filepath.Join(dataDir(), "questions")
}

// dataDir holds the database: DOMESTIC_DISPUTE_DATA_DIR, else .dev in development and /data in production.
func dataDir() string {
	if d := os.Getenv("DOMESTIC_DISPUTE_DATA_DIR"); d != "" {
		return d
	}
	if os.Getenv("APP_ENV") == "dev" {
		return ".dev"
	}
	return "/data"
}

// requestSettings reads what the request log trusts: HTTP_TRUSTED_PROXIES, HTTP_DIRECT_CLIENTS, HTTP_MONITORS and HTTP_HOSTS.
func requestSettings() (server.Requests, error) {
	r := server.Requests{
		TrustedProxies: list(os.Getenv("HTTP_TRUSTED_PROXIES")),
		Monitors:       list(os.Getenv("HTTP_MONITORS")),
		Hosts:          list(os.Getenv("HTTP_HOSTS")),
	}
	if v := strings.TrimSpace(os.Getenv("HTTP_DIRECT_CLIENTS")); v != "" {
		direct, err := strconv.ParseBool(v)
		if err != nil {
			return r, fmt.Errorf("config: HTTP_DIRECT_CLIENTS=%q must be true or false", v)
		}
		r.DirectClients = direct
	}
	return r, nil
}

// list splits a comma-separated setting, dropping blanks.
func list(v string) []string {
	var out []string
	for item := range strings.SplitSeq(v, ",") {
		if item = strings.TrimSpace(item); item != "" {
			out = append(out, item)
		}
	}
	return out
}

// addr is the listen address, DOMESTIC_DISPUTE_ADDR or :3200.
func addr() string {
	if a := os.Getenv("DOMESTIC_DISPUTE_ADDR"); a != "" {
		return a
	}
	return ":3200"
}

// version is the deployed release, from DOMESTIC_DISPUTE_VERSION.
func version() string {
	if v := os.Getenv("DOMESTIC_DISPUTE_VERSION"); v != "" {
		return v
	}
	return "dev"
}
