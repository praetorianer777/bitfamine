package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/praetorianer777/bitfamine/internal/advisor"
	"github.com/praetorianer777/bitfamine/internal/chronicle"
	"github.com/praetorianer777/bitfamine/internal/config"
	"github.com/praetorianer777/bitfamine/internal/courier"
	"github.com/praetorianer777/bitfamine/internal/court"
	"github.com/praetorianer777/bitfamine/internal/game"
	"github.com/praetorianer777/bitfamine/internal/interview"
	"github.com/praetorianer777/bitfamine/internal/jobs"
	"github.com/praetorianer777/bitfamine/internal/llm"
	"github.com/praetorianer777/bitfamine/internal/negotiate"
	"github.com/praetorianer777/bitfamine/internal/npc"
	"github.com/praetorianer777/bitfamine/internal/press"
	"github.com/praetorianer777/bitfamine/internal/quest"
	"github.com/praetorianer777/bitfamine/internal/rival"
	"github.com/praetorianer777/bitfamine/internal/worldevent"
)

func newLLM(settings config.Settings) (*llm.Client, error) {
	return llmClient(settings.LLM)
}

func llmClient(s config.LLM) (*llm.Client, error) {
	if s.URL == "" {
		return nil, errors.New("the LLM is off: set BITFAMINE_LLM_URL")
	}
	return llm.New(llm.Config{
		URL: s.URL, Key: s.Key, Model: s.Model,
		Slots: s.Slots, FreeSlots: s.FreeSlots, Timeout: s.Timeout, Retries: s.Retries,
	}), nil
}

// jobHandlers lists every kind of LLM job the server runs.
var jobHandlers = map[string]jobs.Handler{
	game.NPCTurnJob:            npc.Handler(),
	game.PlayerTurnJob:         rival.Handler(),
	game.OfferAnswerJob:        negotiate.Handler(negotiate.Parties),
	game.WorldEventJob:         worldevent.Handler(),
	game.CourierJob:            courier.Handler(),
	game.ChronicleJob:          chronicle.Handler(),
	game.AdvisorJob:            advisor.Handler(),
	game.PressJob:              press.Handler(),
	game.VerdictJob:            court.Handler(),
	game.QuestJob:              quest.Handler(),
	game.InterviewQuestionsJob: interview.QuestionsHandler(),
	game.InterviewRatingJob:    interview.RatingHandler(),
}

func newQueue(conn *sql.DB, settings config.Settings) *jobs.Queue {
	queue := &jobs.Queue{DB: conn, Model: settings.LLM.Model, Handlers: jobHandlers, MaxAttempts: 3,
		Workers: settings.LLM.Slots, Thinking: kinds(settings.LLM.Thinking),
		Route: func(ctx context.Context, job jobs.Job) (string, error) {
			if job.RoundID == 0 || job.SubjectID == 0 {
				return "", nil
			}
			return game.LLMModel(ctx, conn, job.RoundID, job.SubjectID)
		}}
	// Assigned only when on: a nil *llm.Client in the interface would not be nil.
	if client, err := newLLM(settings); err == nil {
		queue.LLM = client
	}
	for name, backend := range settings.LLM.Backends {
		client, err := llmClient(backend)
		if err != nil {
			continue
		}
		if queue.Backends == nil {
			queue.Backends = map[string]jobs.Backend{}
		}
		queue.Backends[name] = jobs.Backend{LLM: client, Thinking: kinds(backend.Thinking)}
		queue.Workers += backend.Slots
	}
	return queue
}

func kinds(list []string) map[string]bool {
	set := map[string]bool{}
	for _, k := range list {
		set[k] = true
	}
	return set
}

var pingSchema = json.RawMessage(`{
  "type": "object",
  "properties": {"headline": {"type": "string", "maxLength": 120}},
  "required": ["headline"],
  "additionalProperties": false
}`)

func cmdLLM(ctx context.Context, settings config.Settings, args []string) error {
	if len(args) != 1 || args[0] != "ping" {
		return errors.New("usage: bitfamine llm ping")
	}
	client, err := newLLM(settings)
	if err != nil {
		return err
	}
	resp, err := client.Chat(ctx, llm.Request{
		Messages: []llm.Message{
			{Role: "system", Content: "You write headlines for The Memory Courier, a satirical trade paper about a memory chip shortage."},
			{Role: "user", Content: "Write one headline: HBM prices rose 12 % overnight."},
		},
		Schema:      pingSchema,
		Temperature: 0.7,
		MaxTokens:   100,
	})
	if err != nil {
		return err
	}
	var reply struct {
		Headline string `json:"headline"`
	}
	if err := json.Unmarshal([]byte(resp.Content), &reply); err != nil || reply.Headline == "" {
		return fmt.Errorf("the reply does not match the schema: %s", resp.Content)
	}
	fmt.Printf("%s\n\nmodel %s, %d+%d tokens, %s\n", reply.Headline, resp.Model, resp.PromptTokens, resp.CompletionTokens, resp.Duration.Round(10e6))
	return nil
}
