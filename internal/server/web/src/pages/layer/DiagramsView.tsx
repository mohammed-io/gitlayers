import { useId, useMemo, useRef, useState, type ReactNode } from "react";
import type { Diagram } from "../../types";
import { IconFit, IconRefresh, IconZoomIn, IconZoomOut } from "../../ui/icons";
import {
  SEQ_LAYOUT,
  layoutSequenceDiagram,
  type SequenceLayout,
} from "./diagram-layout";
import { quietControl } from "../../ui/kit";

const MIN_ZOOM = 40;
const MAX_ZOOM = 200;

function ZoomButton({
  label,
  onClick,
  disabled,
  children,
}: {
  label: string;
  onClick: () => void;
  disabled?: boolean;
  children: ReactNode;
}) {
  return (
    <button
      type="button"
      aria-label={label}
      title={label}
      onClick={onClick}
      disabled={disabled}
      className="focus-ring inline-flex h-11 w-11 shrink-0 items-center justify-center rounded-md text-txt-lo hover:bg-ink-700 hover:text-txt-hi disabled:cursor-not-allowed disabled:opacity-40 sm:h-8 sm:w-8"
    >
      {children}
    </button>
  );
}

function SequenceDiagram({ d, layout, active, select }: { d: Diagram; layout: SequenceLayout; active:number; select:(i:number)=>void }) {
  const markerId = "arw" + useId().replace(/[^a-zA-Z0-9]/g, "");
  const { width, height, boxWidth, xs, rows } = layout;
  const lifelineBottom = height - 14;
  const current = rows[active]?.message;

  return (
    <svg
      width={width}
      height={height}
      viewBox={`0 0 ${width} ${height}`}
      role="group"
      aria-label={d.title}
      style={{ fontFamily: "Inter, sans-serif", display: "block" }}
    >
      <defs>
        <marker
          id={markerId}
          viewBox="0 0 10 10"
          refX="9"
          refY="5"
          markerWidth="7"
          markerHeight="7"
          orient="auto"
        >
          <path d="M0 0L10 5L0 10z" fill="context-stroke" />
        </marker>
      </defs>

      {d.participants.map((participant, index) => (
        <g key={index}>
          <rect
            x={xs[index] - boxWidth / 2}
            y={SEQ_LAYOUT.top}
            width={boxWidth}
            height={SEQ_LAYOUT.boxHeight}
            rx={8}
            fill={current?.from===index ? "#19342e" : current?.to===index ? "#202d43" : "#1b1b1f"}
            stroke={current?.from===index ? "#62dfaa" : current?.to===index ? "#85b8ff" : "#45454f"}
          />
          <text
            x={xs[index]}
            y={SEQ_LAYOUT.top + SEQ_LAYOUT.boxHeight / 2 + 5}
            textAnchor="middle"
            fontSize={14}
            fontWeight={600}
            fill="#ececee"
          >
            {participant.name}
          </text>
          <line
            x1={xs[index]}
            y1={SEQ_LAYOUT.top + SEQ_LAYOUT.boxHeight}
            x2={xs[index]}
            y2={lifelineBottom}
            stroke="#3a3a41"
            strokeDasharray="4 4"
          />
        </g>
      ))}

      {rows.map((row, index) => (
        <g key={index} role="button" tabIndex={0} aria-pressed={active===index}
          aria-label={`Step ${index+1}: ${row.message.label}`}
          className="cursor-pointer outline-none focus-visible:[&>rect]:stroke-acc-blue"
          onClick={()=>select(index)}
          onKeyDown={event=>{if(event.key==="Enter" || event.key===" "){event.preventDefault();select(index);}}}>
          <rect x="4" y={row.textY-19} width={width-8} height={Math.max(row.y-row.textY+34, row.lines.length*SEQ_LAYOUT.lineHeight+24)}
            rx="7" fill={active===index ? "#202934" : "transparent"} />
          <circle cx="23" cy={row.y} r="12" fill={active===index ? "#62dfaa" : "#292932"}/>
          <text x="23" y={row.y+4} fontSize="12" fontWeight="600" textAnchor="middle" fill={active===index ? "#10211a" : "#b4b4bc"}>{index+1}</text>
          {row.lines.map((line, lineIndex) => (
            <text
              key={lineIndex}
              x={row.textX}
              y={row.textY + lineIndex * SEQ_LAYOUT.lineHeight}
              textAnchor={row.textAnchor}
              fontSize={SEQ_LAYOUT.fontSize}
              fill={active===index ? "#f4f4f6" : "#c7c7d0"}
              stroke={active===index ? "#202934" : "#131316"}
              strokeWidth={5} paintOrder="stroke"
            >
              {line}
            </text>
          ))}
          {row.message.self ? (
            <path
              d={`M ${row.x1} ${row.y} h 46 v 26 h -40`}
              fill="none"
              stroke={active===index ? "#62dfaa" : "#9197a5"}
              strokeWidth={1.5}
              markerEnd={`url(#${markerId})`}
            />
          ) : (
            <line
              x1={row.x1}
              y1={row.y}
              x2={row.x2}
              y2={row.y}
              stroke={active===index ? "#62dfaa" : "#9197a5"}
              strokeWidth={1.5}
              markerEnd={`url(#${markerId})`}
            />
          )}
        </g>
      ))}
    </svg>
  );
}

function DiagramCard({ d }: { d: Diagram }) {
  const layout = useMemo(() => layoutSequenceDiagram(d), [d]);
  const [zoom, setZoom] = useState(100);
  const [active,setActive] = useState(0);
  const [steps,setSteps] = useState(() => window.matchMedia("(max-width: 720px)").matches);
  const current = d.messages[active];
  const move = (index:number) => {
    setActive(index);
    const el = scrollRef.current;
    const row = layout.rows[index];
    if (!el || !row) return;
    // The page scrolls, not the diagram: bring the step into view only if needed.
    el.scrollTo({left:Math.max(0,row.textX*scale-el.clientWidth/2)});
    el.querySelectorAll('[role="button"]')[index]?.scrollIntoView({block:"nearest"});
  };
  const scrollRef = useRef<HTMLDivElement | null>(null);
  const scale = zoom / 100;

  const fitToWidth = () => {
    const el = scrollRef.current;
    if (!el) return;
    const styles = window.getComputedStyle(el);
    const padding =
      (parseFloat(styles.paddingLeft) || 0) + (parseFloat(styles.paddingRight) || 0);
    const available = Math.max(160, el.clientWidth - padding);
    const next = Math.round((available / layout.width) * 100);
    setZoom(Math.max(MIN_ZOOM, Math.min(MAX_ZOOM, next)));
  };

  return (
    <section className="mx-3 mb-4 overflow-clip rounded-lg border border-ink-700 bg-ink-900 sm:mx-4">
      <div className="flex min-h-12 flex-wrap items-center gap-x-3 gap-y-1 border-b border-ink-700 px-3 py-2">
        <h2 className="min-w-0 flex-[1_1_16rem] break-words text-base font-semibold leading-snug text-txt-hi" title={d.title}>
          {d.title}
          {d.note && <span className="mt-1 block max-w-[70ch] text-sm font-normal leading-relaxed text-txt-mid">{d.note}</span>}
        </h2>
        <button className={quietControl} onClick={()=>setSteps(!steps)}>{steps ? "Show diagram" : "Read as steps"}</button>
        {!steps && <div className="flex shrink-0 items-center gap-0.5">
          <span className="mr-1 w-10 text-right font-mono text-xs tabular-nums text-txt-lo">
            {zoom}%
          </span>
          <ZoomButton
            label="Zoom out"
            onClick={() => setZoom((value) => Math.max(MIN_ZOOM, value - 10))}
            disabled={zoom <= MIN_ZOOM}
          >
            <IconZoomOut size={14} />
          </ZoomButton>
          <ZoomButton
            label="Zoom in"
            onClick={() => setZoom((value) => Math.min(MAX_ZOOM, value + 10))}
            disabled={zoom >= MAX_ZOOM}
          >
            <IconZoomIn size={14} />
          </ZoomButton>
          <ZoomButton label="Fit to width" onClick={fitToWidth}>
            <IconFit size={14} />
          </ZoomButton>
          <ZoomButton label="Reset zoom to 100%" onClick={() => setZoom(100)}>
            <IconRefresh size={14} />
          </ZoomButton>
        </div>}
      </div>
      {steps ? <ol className="mx-auto max-w-2xl px-4 py-3">
        {d.messages.map((m,i)=><li className="relative flex gap-3 pb-5 last:pb-1" key={i}>
          {i<d.messages.length-1 && <span className="absolute bottom-0 left-3 top-6 w-px bg-ink-500"/>}
          <span className="flex h-6 w-6 shrink-0 items-center justify-center rounded-full bg-ink-600 text-xs tabular-nums text-txt-hi">{i+1}</span>
          <div className="min-w-0 break-words"><div className="text-sm font-semibold leading-6 text-[#84e2be]">{d.participants[m.from]?.name} <span className="text-txt-mid">{m.self ? "↻" : "→"}</span> {!m.self && <span className="text-[#add4ff]">{d.participants[m.to]?.name}</span>}</div>
          <p className="mt-1 text-sm leading-relaxed text-txt-hi">{m.label}</p></div>
        </li>)}
      </ol> : <>
      {current && <div className="sticky top-14 z-10 flex items-center gap-3 border-b border-ink-700 bg-ink-900 px-3 py-2">
        <button aria-label="Previous step" className="focus-ring h-11 w-11 shrink-0 rounded-md border border-ink-600 text-lg disabled:opacity-40 sm:h-8 sm:w-8" onClick={()=>move(active-1)} disabled={!active}>‹</button>
        <div className="min-w-0 flex-1 break-words text-center text-sm" aria-live="polite">
          <span className="text-xs text-txt-mid">Step {active+1} of {d.messages.length}</span>
          <div className="font-semibold"><span className="text-[#84e2be]">{d.participants[current.from]?.name}</span> {current.self ? "↻" : <>→ <span className="text-[#add4ff]">{d.participants[current.to]?.name}</span></>}</div>
        </div>
        <button aria-label="Next step" className="focus-ring h-11 w-11 shrink-0 rounded-md border border-ink-600 text-lg disabled:opacity-40 sm:h-8 sm:w-8" onClick={()=>move(active+1)} disabled={active===d.messages.length-1}>›</button>
      </div>}
      <div ref={scrollRef} className="overflow-x-auto p-3 [&_[role=button]]:scroll-mt-32">
        <div
          className="mx-auto overflow-hidden"
          style={{ width: layout.width * scale, height: layout.height * scale }}
        >
          <div
            style={{
              transform: `scale(${scale})`,
              transformOrigin: "top left",
              width: layout.width,
            }}
          >
            <SequenceDiagram d={d} layout={layout} active={active} select={setActive} />
          </div>
        </div>
      </div></>}
    </section>
  );
}

export function DiagramsView({ diagrams }: { diagrams: Diagram[] }) {
  if (diagrams.length === 0) {
    return (
      <div className="mx-3 mb-4 rounded-lg border border-ink-700 bg-ink-900 px-3 py-12 text-center text-sm text-txt-lo sm:mx-4">
        No diagrams in this layer.
      </div>
    );
  }
  return (
    <>
      {diagrams.map((diagram, index) => (
        <DiagramCard key={index} d={diagram} />
      ))}
    </>
  );
}
