import { Mic } from "lucide-react";
import { useState } from "react";
import { Badge, Button, Card } from "../components/ui";
import { useI18n } from "../i18n";
import type { Params, RoundView } from "./types";

type Act = (kind: string, params: Params) => Promise<boolean>;

export function useInterviewQuestions() {
  const { label } = useI18n();
  return (topic: string, questions?: string[]) =>
    questions && questions.length > 0
      ? questions
      : ["a", "b"].map((k) =>
          label(`interview.questions.${topic}.${k}`, label(`interview.questions.default.${k}`)),
        );
}

export function Interview({ view, act }: { view: RoundView; act: Act }) {
  const { t, label } = useI18n();
  const questionsFor = useInterviewQuestions();
  const [text, setText] = useState("");
  const iv = view.interview;
  if (!iv) return null;
  const questions = questionsFor(iv.topic, iv.questions);
  const hours = Math.max(
    0,
    Math.round(((iv.deadline_tick - view.round.current_tick) * 24) / view.round.ticks_per_day),
  );
  return (
    <Card title={t("interview.title")} icon={<Mic className="size-4" />}>
      <div className="flex flex-wrap items-center gap-2 text-sm">
        <Badge tone="hot">{label(`interview.topics.${iv.topic}`, iv.topic)}</Badge>
        {(!iv.questions || iv.questions.length === 0) && <Badge>{t("dashboard.newsWire")}</Badge>}
        <span className="text-muted">{t("interview.deadline", { hours })}</span>
      </div>
      <ol className="mt-2 list-decimal space-y-1 pl-5 text-sm italic">
        {questions.map((q) => (
          <li key={q}>{q}</li>
        ))}
      </ol>
      <form
        className="mt-3 flex flex-col gap-2"
        onSubmit={async (e) => {
          e.preventDefault();
          if (await act("answer_interview", { interview_id: iv.id, text })) setText("");
        }}
      >
        <textarea
          value={text}
          onChange={(e) => setText(e.target.value)}
          maxLength={view.rules.max_answer}
          rows={4}
          placeholder={t("interview.placeholder")}
          aria-label={t("interview.answer")}
          className="w-full rounded-md border border-rule bg-panel px-3 py-2 text-sm"
        />
        <div className="flex flex-wrap items-center justify-between gap-2">
          <span className="text-xs text-muted">{t("interview.hint")}</span>
          <Button size="sm" type="submit" disabled={text.trim() === ""}>
            {t("interview.submit")}
          </Button>
        </div>
      </form>
    </Card>
  );
}
