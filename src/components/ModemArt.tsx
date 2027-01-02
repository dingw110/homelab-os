import type { ReactNode } from "react";

export type ModemIdentity = { manufacturer?: string; name?: string };

// Original drawings of M.2 modules lying on their side, 160 x 84, edge connector on the left.
const repeat = (n: number, draw: (i: number) => ReactNode) => Array.from({ length: n }, (_, i) => draw(i));

function Board({ children }: { children: ReactNode }) {
  return (
    <>
      <path d="M8 0H157Q160 0 160 3V34A8 8 0 0 0 160 50V81Q160 84 157 84H8V67H0V20H8Z" fill="#15181d" stroke="#050608" strokeWidth="1.5" />
      {repeat(14, (i) => i !== 10 && <rect key={i} x="0" y={22 + i * 3.1} width="7" height="2" fill="url(#bk-gold)" />)}
      {children}
    </>
  );
}

function Coax({ x, y }: { x: number; y: number }) {
  return (
    <g transform={`translate(${x} ${y})`}>
      <rect x="-4.5" y="-4.5" width="9" height="9" rx="1" fill="url(#bk-jack)" />
      <circle r="3.2" fill="#24272c" stroke="url(#bk-gold)" strokeWidth="1.3" />
      <circle r="1" fill="url(#bk-gold)" />
    </g>
  );
}

function RM551E() {
  return (
    <Board>
      <path d="M13 4H118V20H141V80H13Z" fill="url(#bk-jack)" stroke="#4d5257" />
      <path d="M13 4H118V20H141V80H13Z" fill="url(#bk-grain)" />
      <circle cx="18" cy="9" r="1.6" fill="#17191c" />
      {[122, 133].map((x) => <rect key={x} x={x} y="6" width="8" height="10" rx="1" fill="url(#bk-cavity)" stroke="#8b8f95" />)}
      {[10, 24, 62, 75].map((y) => <Coax key={y} x={151} y={y} />)}
    </Board>
  );
}

function MT5700M() {
  return (
    <Board>
      <rect x="13" y="4" width="92" height="76" rx="2" fill="url(#bk-jack)" stroke="#4d5257" />
      <rect x="109" y="4" width="32" height="76" rx="2" fill="url(#bk-jack)" stroke="#4d5257" />
      <path d="M113 14H137M113 70H137" stroke="#6d7278" />
      <rect x="18" y="10" width="82" height="64" rx="1.5" fill="#eceef0" />
      {[12, 26, 60, 74].map((y) => <Coax key={y} x={151} y={y} />)}
    </Board>
  );
}

function GenericModule() {
  return (
    <Board>
      <rect x="13" y="6" width="128" height="72" rx="3" fill="url(#bk-body)" stroke="#6c7076" />
      <rect x="18" y="11" width="118" height="62" rx="2" fill="none" stroke="#7d8289" strokeDasharray="3 3" />
      {[16, 68].map((y) => <Coax key={y} x={151} y={y} />)}
    </Board>
  );
}

type ModemModel = {
  id: string;
  Art: () => ReactNode;
  label: { x: number; width: number; ink: string };
};

const generic: ModemModel = { id: "generic", Art: GenericModule, label: { x: 77, width: 108, ink: "#f1f3f5" } };
const known: (ModemModel & { vendor: RegExp; model: RegExp })[] = [
  { id: "rm551e-gl", vendor: /quectel/i, model: /\brm551e-gl\b/i, Art: RM551E, label: { x: 77, width: 118, ink: "#24272c" } },
  { id: "mt5700m-cn", vendor: /\btd[ -]?tech\b/i, model: /\bmt5700m-cn\b/i, Art: MT5700M, label: { x: 59, width: 76, ink: "#24272c" } },
];

/** The artwork for a reported module. A vendor that contradicts the model gets the generic one. */
export function modemModel({ manufacturer, name = "" }: ModemIdentity): ModemModel {
  return known.find((m) => m.model.test(name) && (!manufacturer || m.vendor.test(manufacturer))) ?? generic;
}

export function ModemArt({ identity }: { identity: ModemIdentity }) {
  const { id, Art, label } = modemModel(identity);
  const name = identity.name ?? "";
  const text = name.length > 22 ? name.slice(0, 21) + "…" : name;
  const maker = identity.manufacturer && identity.manufacturer.length <= 16 ? identity.manufacturer : "";
  return (
    <g data-modem={id}>
      <Art />
      <g fill={label.ink} fontFamily="Arial, sans-serif" fontWeight="bold" textAnchor="middle">
        {maker && <text x={label.x} y="32" fontSize="11">{maker}</text>}
        {text && <text x={label.x} y="52" fontSize={Math.min(16, label.width / (text.length * 0.66))}>{text}</text>}
      </g>
    </g>
  );
}
