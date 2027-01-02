import { memo, type ReactNode } from "react";
import { h5000m } from "./chassisModels";
import { ModemArt, type ModemIdentity } from "./ModemArt";

// Original drawing of the H5000M: the cover is cut open above the board, its front strip
// keeps the logo and LEDs, and the socket side is unfolded below. Antennas are left out.
const repeat = (n: number, draw: (i: number) => ReactNode) => Array.from({ length: n }, (_, i) => draw(i));
const { fan } = h5000m.sensors;
const levelRadius = 27;
const levelLength = 2 * Math.PI * levelRadius;

const Interior = memo(function Interior() {
  return (
    <g>
      <rect x="10" y="8" width="400" height="240" rx="13" fill="url(#bk-body)" stroke="#0a0b0c" strokeWidth="2" />
      {[12.5, 401.5].flatMap((x) => repeat(13, (i) => (
        <rect key={x + ":" + i} x={x} y={26 + i * 11.6} width="6" height="6.6" rx="2" fill="#050607" />
      )))}
      <rect x="22" y="20" width="376" height="170" rx="5" fill="#0c0e11" stroke="#5d6064" />
      <rect x="27" y="25" width="366" height="104" rx="3" fill="#15231f" stroke="#2c4038" />
      <path d="M204 40H236V74M204 52H226V88H244M204 112H232V122M204 100H240" stroke="#3d5a4e" strokeWidth="1.4" fill="none" />
      {[[212, 62], [212, 72], [232, 96], [212, 106]].map(([x, y]) => (
        <rect key={x + ":" + y} x={x} y={y} width="9" height="5" rx="1" fill="url(#bk-gold)" opacity=".75" />
      ))}
      <g data-part="heatsink">
        <rect x="27" y="126" width="366" height="60" rx="3" fill="#08090b" />
        {repeat(8, (i) => <rect key={i} x="30" y={129 + i * 7} width="360" height="4" rx="1" fill="url(#bk-top)" />)}
      </g>
      {[[33, 32], [385, 32], [33, 180], [385, 180]].map(([x, y]) => (
        <use key={x + ":" + y} href="#bk-screw" transform={`translate(${x} ${y}) rotate(${x + y}) scale(.4)`} />
      ))}
    </g>
  );
});

// The board has no tachometer, so the blades stand still and a ring shows the level.
function Fan({ level }: { level?: number }) {
  return (
    <g data-part="fan" transform={`translate(${fan.x} ${fan.y})`}>
      <path d="M-20 -58H50Q60 -58 60 -46V0A60 60 0 1 1 -20 -56Z" fill="url(#bk-face)" stroke="#070809" strokeWidth="2" />
      <circle r="54" fill="#030405" />
      {repeat(36, (i) => (
        <path key={i} transform={`rotate(${i * 10})`} d="M-3 -30C-6 -38 -3 -47 5 -51L8 -49C2 -45 0 -38 1 -30Z" fill="url(#bk-blade)" stroke="#3f464f" strokeWidth=".7" />
      ))}
      <circle r="31" fill="url(#bk-head)" stroke="#060708" />
      {level !== undefined && (
        <circle data-fan-level={level} r={levelRadius} fill="none" stroke="#4fe1ff" strokeWidth="3" transform="rotate(-90)"
          strokeDasharray={`${(levelLength * level) / 100} ${levelLength}`} />
      )}
    </g>
  );
}

const Cover = memo(function Cover() {
  return (
    <g>
      <path d="M10 192H124L138 183H410V235Q410 248 397 248H23Q10 248 10 235Z" fill="url(#bk-top)" />
      <path d="M10 192H124L138 183H410V235Q410 248 397 248H23Q10 248 10 235Z" fill="url(#bk-grain)" />
      <path d="M10 192H124L138 183H410" stroke="#a3a6aa" strokeWidth="1.6" fill="none" />
      <g data-part="logo" transform={`translate(${h5000m.logo.x} ${h5000m.logo.y})`} fill="none" stroke="#1b1c1f" strokeWidth="4" strokeLinejoin="round">
        <path d="M-10 -16V-4L10 6V17M10 -16V-7L-10 4V17" />
        <path d="M-11 -16V-4L9 6V17M9 -16V-7L-11 4V17" stroke="#7b7e83" strokeWidth="1" />
      </g>
      {h5000m.leds.map(({ x, y }) => (
        <g key={x} data-part="led" transform={`translate(${x} ${y})`}>
          <circle r="4.2" fill="#0a0b0d" />
          <circle r="2.8" fill="#8f959c" />
        </g>
      ))}
    </g>
  );
});

const SocketSide = memo(function SocketSide() {
  return (
    <g>
      <rect x="10" y="255" width="400" height="60" rx="5" fill="url(#bk-body)" stroke="#0a0b0c" strokeWidth="2" />
      <rect x="10" y="255" width="400" height="60" rx="5" fill="url(#bk-grain)" />
      <path d="M14 256.5H406" stroke="#888a8c" strokeWidth="1.2" />
      {h5000m.ports.map(({ x, y }) => (
        <g key={x} data-part="rj45" transform={`translate(${x} ${y})`}>
          <rect x="-27" y="-21" width="54" height="42" rx="2" fill="url(#bk-jack)" stroke="#0c0d0f" strokeWidth="2" />
          <path d="M-22 16V-9H-13V-16H13V-9H22V16Z" fill="url(#bk-cavity)" stroke="#050608" />
          {repeat(8, (i) => <rect key={i} x={-10.5 + i * 2.8} y="-14" width="1.5" height="8" fill="url(#bk-gold)" />)}
        </g>
      ))}
      <g data-part="power" transform={`translate(${h5000m.power.x} ${h5000m.power.y})`}>
        <rect x="-15" y="-8" width="30" height="16" rx="8" fill="url(#bk-jack)" stroke="#0c0d0f" strokeWidth="1.5" />
        <rect x="-11.5" y="-4.5" width="23" height="9" rx="4.5" fill="url(#bk-cavity)" />
        <rect x="-7" y="-1.2" width="14" height="2.4" rx="1" fill="url(#bk-gold)" />
        <path d="M-33 -5A6 6 0 1 0 -26 -5M-29.500 -8V-1" stroke="#ececee" strokeWidth="1.6" strokeLinecap="round" fill="none" />
      </g>
    </g>
  );
});

export function H5000Art({ modem, fanLevel }: { modem: ModemIdentity; fanLevel?: number }) {
  const { width, height } = h5000m.view;
  return (
    <svg viewBox={`0 0 ${width} ${height}`} className="block w-full" aria-hidden="true">
      <Interior />
      <Fan level={fanLevel} />
      <g transform={`translate(${h5000m.modem.x} ${h5000m.modem.y})`}><ModemArt identity={modem} /></g>
      <Cover />
      <SocketSide />
    </svg>
  );
}
