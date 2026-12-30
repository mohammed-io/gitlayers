import {
  STEP_IDS,
  STEP_LABELS,
  engineerByDefault,
  resolve,
  runsDependencyCheck,
  writesForEngineer,
  type ModelSettings,
  type StepChoice,
  type StepID,
} from "../../lib/model-settings";
import { ModelPicker } from "./ModelPicker";
import { Row, Section } from "./ui";

function StepSwitch({ label, on, disabled, onClick }: { label: string; on: boolean; disabled?: boolean; onClick: () => void }) {
  return (
    <button type="button" role="switch" aria-checked={on} aria-label={`Run ${label}`} disabled={disabled} onClick={onClick} className="focus-ring inline-flex h-9 w-11 shrink-0 items-center self-center rounded-full disabled:cursor-not-allowed disabled:opacity-40">
      <span className={`flex h-5 w-9 rounded-full p-0.5 transition-colors ${on ? "justify-end bg-[#62dfaa]" : "bg-ink-500"}`}>
        <span className="size-4 rounded-full bg-ink-950" />
      </span>
    </button>
  );
}

// Part of the security review, so it sits under it and cannot run without it.
// Its own on/off choice is kept while the review is off.
function DependencyCheck({ draft, onChange }: { draft: ModelSettings; onChange: (next: ModelSettings) => void }) {
  const needsSecurity = Boolean(draft.steps.security.disabled);
  const description = needsSecurity
    ? "Turn on Security to run it."
    : `Checks changed lock files without a model${draft.depsDisabled ? ". Skipped in new runs." : ""}`;
  return (
    <div className="pl-4">
      <Row title="Dependency check" description={description}>
        <StepSwitch
          label="Dependency check"
          on={runsDependencyCheck(draft)}
          disabled={needsSecurity}
          onClick={() => onChange({ ...draft, depsDisabled: !draft.depsDisabled })}
        />
      </Row>
    </div>
  );
}

export function ModelsTab({ draft, onChange }: { draft: ModelSettings; onChange: (next: ModelSettings) => void }) {
  const setStep = (step: StepID, patch: Partial<StepChoice>) =>
    onChange({ ...draft, steps: { ...draft.steps, [step]: { ...draft.steps[step], ...patch } } });

  return (
    <>
      <Section title="Default" note="Every review step uses this unless it, or its provider, says otherwise.">
        <Row title="Model">
          <ModelPicker
            label="Default"
            value={{ provider: draft.defaultProvider, model: draft.defaultModel, effort: draft.defaultEffort }}
            inherited={{ provider: draft.defaultProvider, model: "", effort: "" }}
            onChange={(c) =>
              onChange({
                ...draft,
                // Clearing the default keeps the provider and drops its model.
                defaultProvider: c.provider || draft.defaultProvider,
                defaultModel: c.model,
                defaultEffort: c.effort,
              })
            }
          />
        </Row>
      </Section>

      <Section title="Review steps" note="Leave a field empty to inherit.">
        {STEP_IDS.map((step) => {
          const choice = draft.steps[step];
          const used = resolve(draft, step);
          // What the step would use with its own fields empty.
          const inherited = resolve(
            { ...draft, steps: { ...draft.steps, [step]: { ...choice, model: "", effort: "" } } },
            step,
          );
          const row = (
            <Row
              key={step}
              title={STEP_LABELS[step].label}
              description={choice.disabled ? `${STEP_LABELS[step].hint}. Skipped in new runs.` : STEP_LABELS[step].hint}
            >
              <div className="flex min-w-0 flex-col gap-1">
                <ModelPicker
                  label={STEP_LABELS[step].label}
                  value={choice}
                  inherited={{ ...inherited, provider: used.provider }}
                  onChange={(c) => setStep(step, c)}
                />
                <label className="flex min-h-9 cursor-pointer items-center gap-2 text-xs text-txt-lo has-[:disabled]:cursor-not-allowed has-[:disabled]:opacity-40 sm:min-h-6">
                  <input
                    type="checkbox"
                    className="focus-ring size-3.5 accent-[#62dfaa]"
                    aria-label={`${STEP_LABELS[step].label}: explain for a new engineer`}
                    checked={writesForEngineer(draft, step)}
                    // Hunk explanations and drawing one layer still use a
                    // skipped Describe or Diagrams step, so theirs stay live.
                    disabled={choice.disabled && (step === "security" || step === "review")}
                    // The default is stored as no choice at all.
                    onChange={(e) => setStep(step, { forEngineer: e.target.checked === engineerByDefault(step) ? undefined : e.target.checked })}
                  />
                  Explain for a new engineer
                </label>
              </div>
              {step === "layers" ? (
                // Everything else is organised by layers, so it always runs.
                <span className="hidden w-11 shrink-0 sm:block" />
              ) : (
                <StepSwitch label={STEP_LABELS[step].label} on={!choice.disabled} onClick={() => setStep(step, { disabled: !choice.disabled })} />
              )}
            </Row>
          );
          return step === "security" ? (
            <div key={step}>
              {row}
              <DependencyCheck draft={draft} onChange={onChange} />
            </div>
          ) : (
            row
          );
        })}
      </Section>
    </>
  );
}
