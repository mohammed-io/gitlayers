import {
  STEP_IDS,
  STEP_LABELS,
  resolve,
  type ModelSettings,
  type StepChoice,
  type StepID,
} from "../../lib/model-settings";
import { ModelPicker } from "./ModelPicker";
import { Row, Section } from "./ui";

function StepSwitch({ label, on, onClick }: { label: string; on: boolean; onClick: () => void }) {
  return (
    <button type="button" role="switch" aria-checked={on} aria-label={`Run ${label}`} onClick={onClick} className="focus-ring inline-flex h-9 w-11 shrink-0 items-center self-center rounded-full">
      <span className={`flex h-5 w-9 rounded-full p-0.5 transition-colors ${on ? "justify-end bg-[#62dfaa]" : "bg-ink-500"}`}>
        <span className="size-4 rounded-full bg-ink-950" />
      </span>
    </button>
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
          return (
            <Row
              key={step}
              title={STEP_LABELS[step].label}
              description={choice.disabled ? `${STEP_LABELS[step].hint}. Skipped in new runs.` : STEP_LABELS[step].hint}
            >
              <ModelPicker
                label={STEP_LABELS[step].label}
                value={choice}
                inherited={{ ...inherited, provider: used.provider }}
                onChange={(c) => setStep(step, c)}
              />
              {step === "layers" ? (
                // Everything else is organised by layers, so it always runs.
                <span className="hidden w-11 shrink-0 sm:block" />
              ) : (
                <StepSwitch label={STEP_LABELS[step].label} on={!choice.disabled} onClick={() => setStep(step, { disabled: !choice.disabled })} />
              )}
            </Row>
          );
        })}
        <Row title="Dependency check" description={draft.depsDisabled ? "Checks changed lock files without a model. Skipped in new runs." : "Checks changed lock files without a model"}>
          <StepSwitch label="Dependency check" on={!draft.depsDisabled} onClick={() => onChange({ ...draft, depsDisabled: !draft.depsDisabled })} />
        </Row>
      </Section>
    </>
  );
}
