// Command bitfamine runs the game server and its admin tasks.
package main

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/praetorianer777/bitfamine/frontend"
	"github.com/praetorianer777/bitfamine/internal/auth"
	"github.com/praetorianer777/bitfamine/internal/bot"
	"github.com/praetorianer777/bitfamine/internal/config"
	"github.com/praetorianer777/bitfamine/internal/db"
	"github.com/praetorianer777/bitfamine/internal/game"
	"github.com/praetorianer777/bitfamine/internal/notify"
	"github.com/praetorianer777/bitfamine/internal/npc"
	"github.com/praetorianer777/bitfamine/internal/rival"
	"github.com/praetorianer777/bitfamine/internal/scheduler"
	"github.com/praetorianer777/bitfamine/internal/web"
)

const usage = `usage: bitfamine <command> [flags]

commands:
  serve        run the web server
  migrate      apply pending database migrations
  invite       create a single-use invite link
  round        manage rounds: create, list, start, pause, resume, finish, delete, advance, add-bot, add-llm, add-npc
  simulate     play a whole round with bots and NPCs only, without a database
  llm          check the connection to the LLM server: llm ping
  healthcheck  exit 0 if the local server answers /healthz (for Docker)
`

func main() {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	settings, err := config.FromEnv()
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	commands := map[string]func(context.Context, config.Settings, []string) error{
		"serve":       cmdServe,
		"migrate":     cmdMigrate,
		"invite":      cmdInvite,
		"round":       cmdRound,
		"simulate":    cmdSimulate,
		"llm":         cmdLLM,
		"healthcheck": cmdHealthcheck,
	}
	run, ok := commands[os.Args[1]]
	if !ok {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	if err := run(ctx, settings, os.Args[2:]); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func openDB(ctx context.Context, settings config.Settings) (*sql.DB, error) {
	conn, err := db.Open(settings.DBPath)
	if err != nil {
		return nil, err
	}
	if _, err := db.Migrate(ctx, conn); err != nil {
		conn.Close()
		return nil, err
	}
	return conn, nil
}

func cmdMigrate(ctx context.Context, settings config.Settings, args []string) error {
	conn, err := db.Open(settings.DBPath)
	if err != nil {
		return err
	}
	defer conn.Close()
	applied, err := db.Migrate(ctx, conn)
	if err != nil {
		return err
	}
	if len(applied) == 0 {
		fmt.Println("database is up to date")
	} else {
		fmt.Println("applied migrations:", applied)
	}
	return nil
}

func cmdInvite(ctx context.Context, settings config.Settings, args []string) error {
	flags := flag.NewFlagSet("invite", flag.ExitOnError)
	admin := flags.Bool("admin", false, "the new account becomes an admin")
	days := flags.Int("days", 7, "days until the link expires")
	note := flags.String("note", "", "who the invite is for")
	flags.Parse(args)

	conn, err := openDB(ctx, settings)
	if err != nil {
		return err
	}
	defer conn.Close()
	token, err := auth.CreateInvite(ctx, conn,
		auth.InviteOptions{DaysValid: *days, GrantsAdmin: *admin, Note: *note}, time.Now())
	if err != nil {
		return err
	}
	fmt.Printf("%s/invite/%s\n", settings.BaseURL, token)
	return nil
}

var roundUsage = `usage:
  bitfamine round create NAME [-tick-minutes 15] [-days 35] [-speed 1]
  bitfamine round list
  bitfamine round start|pause|resume|finish|delete ID
  bitfamine round advance ID [-count 1]   run ticks ahead of the clock (testing)
  bitfamine round add-bot ID -strategy S [-name NAME]   strategies: ` + strings.Join(bot.Names(), ", ") + `
  bitfamine round add-llm ID [-archetype A] [-style S] [-name NAME] [-model BACKEND]   styles: ` + strings.Join(rival.Styles(), ", ") + `
  bitfamine round add-npc ID -persona P                 personas: ` + strings.Join(npc.Keys(), ", ") + `, all
`

func cmdRound(ctx context.Context, settings config.Settings, args []string) error {
	if len(args) == 0 {
		fmt.Fprint(os.Stderr, roundUsage)
		os.Exit(2)
	}
	conn, err := openDB(ctx, settings)
	if err != nil {
		return err
	}
	defer conn.Close()
	now := time.Now()

	sub, args := args[0], args[1:]
	if sub == "list" {
		rounds, err := game.ListRounds(ctx, conn)
		if err != nil {
			return err
		}
		for _, r := range rounds {
			fmt.Printf("%d\t%s\ttick %d/%d\t%s\n", r.ID, r.Status, r.CurrentTick, r.TotalTicks, r.Name)
		}
		return nil
	}
	if sub == "create" {
		flags := flag.NewFlagSet("round create", flag.ExitOnError)
		tickMinutes := flags.Int64("tick-minutes", 15, "minutes per tick; must divide a day")
		days := flags.Int64("days", 35, "length of the round in game days")
		speed := flags.Int64("speed", 1, "round speed, one of 1, 2, 5, 10: divides construction times, multiplies production and demand")
		if len(args) == 0 {
			fmt.Fprint(os.Stderr, roundUsage)
			os.Exit(2)
		}
		name := args[0]
		flags.Parse(args[1:])
		id, err := game.CreateRoundWithSpeed(ctx, conn, name, *tickMinutes, *days, *speed, "", now)
		if err != nil {
			return err
		}
		fmt.Println("created round", id)
		return nil
	}

	if len(args) == 0 {
		fmt.Fprint(os.Stderr, roundUsage)
		os.Exit(2)
	}
	id, err := strconv.ParseInt(args[0], 10, 64)
	if err != nil {
		return fmt.Errorf("round id %q is not a number", args[0])
	}
	switch sub {
	case "start":
		return game.StartRound(ctx, conn, id, now)
	case "pause":
		return game.SetPaused(ctx, conn, id, true, now)
	case "resume":
		return game.SetPaused(ctx, conn, id, false, now)
	case "finish":
		return game.FinishRound(ctx, conn, id)
	case "delete":
		return game.DeleteRound(ctx, conn, id)
	case "advance":
		flags := flag.NewFlagSet("round advance", flag.ExitOnError)
		count := flags.Int("count", 1, "how many ticks to run")
		flags.Parse(args[1:])
		tick, err := game.AdvanceRound(ctx, conn, id, *count, now)
		if err != nil {
			return err
		}
		fmt.Printf("round %d is at tick %d\n", id, tick)
		return nil
	case "add-bot":
		flags := flag.NewFlagSet("round add-bot", flag.ExitOnError)
		strategy := flags.String("strategy", "", "the bot's strategy")
		name := flags.String("name", "", "company name; generated when empty")
		flags.Parse(args[1:])
		company, err := game.AddBot(ctx, conn, id, *name, *strategy, now)
		if err != nil {
			return err
		}
		fmt.Printf("added company %d to round %d\n", company, id)
		return nil
	case "add-llm":
		flags := flag.NewFlagSet("round add-llm", flag.ExitOnError)
		archetype := flags.String("archetype", "fab_startup", "the company type")
		style := flags.String("style", rival.Styles()[0], "the play style")
		name := flags.String("name", "", "company name; generated when empty")
		model := flags.String("model", "", "the LLM backend it plays on, from BITFAMINE_LLM_BACKENDS or the admin page; the main model when empty")
		flags.Parse(args[1:])
		company, err := game.AddLLMPlayer(ctx, conn, id, *name, *archetype, *style, *model, now)
		if err != nil {
			return err
		}
		fmt.Printf("added LLM player %d to round %d\n", company, id)
		return nil
	case "add-npc":
		flags := flag.NewFlagSet("round add-npc", flag.ExitOnError)
		persona := flags.String("persona", "", "the NPC persona, or all")
		flags.Parse(args[1:])
		keys := []string{*persona}
		if *persona == "all" {
			keys = npc.Keys()
		}
		for _, key := range keys {
			company, err := npc.Add(ctx, conn, id, key, now)
			if err != nil {
				return fmt.Errorf("%s: %w", key, err)
			}
			fmt.Printf("added %s as company %d to round %d\n", key, company, id)
		}
		return nil
	}
	fmt.Fprint(os.Stderr, roundUsage)
	os.Exit(2)
	return nil
}

func cmdServe(ctx context.Context, settings config.Settings, args []string) error {
	flags := flag.NewFlagSet("serve", flag.ExitOnError)
	host := flags.String("host", "127.0.0.1", "address to listen on")
	port := flags.Int("port", 8000, "port to listen on")
	flags.Parse(args)

	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	conn, err := openDB(ctx, settings)
	if err != nil {
		return err
	}
	defer conn.Close()
	if err := auth.PurgeExpired(ctx, conn, time.Now()); err != nil {
		return err
	}

	notifier, err := notify.New(ctx, conn, settings)
	if err != nil {
		return err
	}
	if notifier.Enabled() {
		log.Info("notifications on", "url", settings.Ntfy.URL)
		go notifier.Work(ctx, 15*time.Second, log)
	}
	if settings.SchedulerEnabled {
		go scheduler.Run(ctx, conn, settings.SchedulerInterval, log)
	}
	queue, registry, err := newQueue(ctx, conn, settings)
	if err != nil {
		return err
	}
	if queue.LLM == nil {
		log.Info("llm off, jobs use their fallbacks")
	} else {
		log.Info("llm on", "url", settings.LLM.URL)
	}
	go queue.Work(ctx, 2*time.Second, log)

	server := &web.Server{DB: conn, Settings: settings, Frontend: frontend.Files(), Log: log, Jobs: queue, LLMBackends: registry, Notify: notifier}
	httpServer := &http.Server{
		Addr:              net.JoinHostPort(*host, strconv.Itoa(*port)),
		Handler:           server.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}
	errs := make(chan error, 1)
	go func() {
		log.Info("listening", "addr", httpServer.Addr)
		errs <- httpServer.ListenAndServe()
	}()
	select {
	case err := <-errs:
		return err
	case <-ctx.Done():
	}
	log.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := httpServer.Shutdown(shutdownCtx); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func cmdHealthcheck(ctx context.Context, settings config.Settings, args []string) error {
	flags := flag.NewFlagSet("healthcheck", flag.ExitOnError)
	port := flags.Int("port", 8000, "port the server listens on")
	flags.Parse(args)

	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	url := fmt.Sprintf("http://127.0.0.1:%d/healthz", *port)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("healthz answered %s", resp.Status)
	}
	return nil
}
