import * as THREE from './h5-three.module.min.js';
import { GLTFLoader } from './h5-GLTFLoader.js';
import { OrbitControls } from './h5-OrbitControls.js';
import { RoomEnvironment } from './h5-RoomEnvironment.js';
export function makeModemSwitcher(baseScene, manifest, assetBase = './') {
  const mount = baseScene.getObjectByName('ModemMount');
  if (!mount) throw Error('Missing ModemMount');
  const loader = new GLTFLoader();
  let active, cableGroup, serial = 0;
  const normalize = s => String(s || '').toUpperCase().replace(/[^A-Z0-9]/g,'');
  const byModel = new Map();
  for (const e of manifest.modules)
    for (const name of [e.name, ...(e.aliases || [])]) byModel.set(normalize(name), e);
  const dispose = group => {
    if (!group) return;
    group.removeFromParent();
    group.traverse(o=>{ if(o.isMesh){o.geometry.dispose(); for(const m of (Array.isArray(o.material)?o.material:[o.material])){ for(const t of Object.values(m)) if(t?.isTexture)t.dispose(); m.dispose();}}});
  };
  return async (reportedModel) => {
    const request = ++serial, entry = byModel.get(normalize(reportedModel));
    if (!entry) { dispose(active); dispose(cableGroup); active = cableGroup = null; return { matched:false, reportedModel }; }
    const {scene} = await loadGLB(loader, entry.name);
    if (request !== serial) {dispose(scene);return {stale:true};}
    dispose(active); dispose(cableGroup);
    active = scene;
    active.position.fromArray(entry.mount_offset_m);
    mount.add(active);
    baseScene.updateMatrixWorld(true);
    cableGroup = new THREE.Group(); cableGroup.name = 'ActiveModemCoax'; baseScene.add(cableGroup);
    // Decorative pigtails, no implied electrical antenna mapping. First 4 only.
    for (let i=0; i<Math.min(4,entry.rf_anchor_names.length); i++) {
      const start=baseScene.getObjectByName('coax_case_anchor_'+i);
      const end=active.getObjectByName(entry.rf_anchor_names[i]);
      if(!start || !end)continue;
      const a=baseScene.worldToLocal(start.getWorldPosition(new THREE.Vector3()));
      const b=baseScene.worldToLocal(end.getWorldPosition(new THREE.Vector3()));
      const c=a.clone().lerp(b,.36);c.y+=.003;
      const d=b.clone();d.y+=.004;d.z-=.004;
      const curve=new THREE.CatmullRomCurve3([a,c,d,b]);
      const mesh=new THREE.Mesh(new THREE.TubeGeometry(curve,24,.00038,6,false),new THREE.MeshStandardMaterial({color:0x191919,roughness:.7}));
      cableGroup.add(mesh);
    }
    return {matched:true,entry};
  };
}

const modules = [
  {
    "name": "RM551E-GL",
    "aliases": [],
    "rf_anchor_names": [
      "rf_anchor_0_RM551E-GL",
      "rf_anchor_1_RM551E-GL",
      "rf_anchor_2_RM551E-GL",
      "rf_anchor_3_RM551E-GL"
    ],
    "mount_offset_m": [
      0,
      0,
      0.0
    ]
  },
  {
    "name": "MT5700M-CN",
    "aliases": [],
    "rf_anchor_names": [
      "rf_anchor_0_MT5700M-CN",
      "rf_anchor_1_MT5700M-CN",
      "rf_anchor_2_MT5700M-CN",
      "rf_anchor_3_MT5700M-CN"
    ],
    "mount_offset_m": [
      0,
      0,
      0.0
    ]
  },
  {
    "name": "RM520N-GL",
    "aliases": [],
    "rf_anchor_names": [
      "rf_anchor_0_RM520N-GL",
      "rf_anchor_1_RM520N-GL",
      "rf_anchor_2_RM520N-GL",
      "rf_anchor_3_RM520N-GL"
    ],
    "mount_offset_m": [
      0,
      0,
      0.0
    ]
  },
  {
    "name": "RM520N-EU",
    "aliases": [],
    "rf_anchor_names": [
      "rf_anchor_0_RM520N-EU",
      "rf_anchor_1_RM520N-EU",
      "rf_anchor_2_RM520N-EU",
      "rf_anchor_3_RM520N-EU"
    ],
    "mount_offset_m": [
      0,
      0,
      0.0
    ]
  },
  {
    "name": "RM521F-GL",
    "aliases": [],
    "rf_anchor_names": [
      "rf_anchor_0_RM521F-GL",
      "rf_anchor_1_RM521F-GL",
      "rf_anchor_2_RM521F-GL",
      "rf_anchor_3_RM521F-GL"
    ],
    "mount_offset_m": [
      0,
      0,
      0.0
    ]
  },
  {
    "name": "RM502Q-AE",
    "aliases": [],
    "rf_anchor_names": [
      "rf_anchor_0_RM502Q-AE",
      "rf_anchor_1_RM502Q-AE",
      "rf_anchor_2_RM502Q-AE",
      "rf_anchor_3_RM502Q-AE"
    ],
    "mount_offset_m": [
      0,
      0,
      0.0
    ]
  },
  {
    "name": "RM500Q-AE",
    "aliases": [],
    "rf_anchor_names": [
      "rf_anchor_0_RM500Q-AE",
      "rf_anchor_1_RM500Q-AE",
      "rf_anchor_2_RM500Q-AE",
      "rf_anchor_3_RM500Q-AE"
    ],
    "mount_offset_m": [
      0,
      0,
      0.0
    ]
  },
  {
    "name": "RM505Q-AE",
    "aliases": [],
    "rf_anchor_names": [
      "rf_anchor_0_RM505Q-AE",
      "rf_anchor_1_RM505Q-AE",
      "rf_anchor_2_RM505Q-AE",
      "rf_anchor_3_RM505Q-AE"
    ],
    "mount_offset_m": [
      0,
      0,
      0.0
    ]
  },
  {
    "name": "RM500Q-GL",
    "aliases": [],
    "rf_anchor_names": [
      "rf_anchor_0_RM500Q-GL",
      "rf_anchor_1_RM500Q-GL",
      "rf_anchor_2_RM500Q-GL",
      "rf_anchor_3_RM500Q-GL"
    ],
    "mount_offset_m": [
      0,
      0,
      0.0
    ]
  },
  {
    "name": "RM500U-CNV",
    "aliases": [],
    "rf_anchor_names": [
      "rf_anchor_0_RM500U-CNV",
      "rf_anchor_1_RM500U-CNV",
      "rf_anchor_2_RM500U-CNV",
      "rf_anchor_3_RM500U-CNV"
    ],
    "mount_offset_m": [
      0,
      0,
      0.0
    ]
  },
  {
    "name": "RM530N-GL",
    "aliases": [],
    "rf_anchor_names": [
      "rf_anchor_0_RM530N-GL",
      "rf_anchor_1_RM530N-GL",
      "rf_anchor_2_RM530N-GL",
      "rf_anchor_3_RM530N-GL"
    ],
    "mount_offset_m": [
      0,
      0,
      0.0
    ]
  },
  {
    "name": "RM510Q-GL",
    "aliases": [],
    "rf_anchor_names": [
      "rf_anchor_0_RM510Q-GL",
      "rf_anchor_1_RM510Q-GL",
      "rf_anchor_2_RM510Q-GL",
      "rf_anchor_3_RM510Q-GL"
    ],
    "mount_offset_m": [
      0,
      0,
      0.0
    ]
  },
  {
    "name": "FM350-GL",
    "aliases": [
      "FM350-GL-00"
    ],
    "rf_anchor_names": [
      "rf_anchor_0_FM350-GL",
      "rf_anchor_1_FM350-GL",
      "rf_anchor_2_FM350-GL",
      "rf_anchor_3_FM350-GL"
    ],
    "mount_offset_m": [
      0,
      0,
      0.0
    ]
  },
  {
    "name": "FM150-AE",
    "aliases": [],
    "rf_anchor_names": [
      "rf_anchor_0_FM150-AE",
      "rf_anchor_1_FM150-AE",
      "rf_anchor_2_FM150-AE",
      "rf_anchor_3_FM150-AE"
    ],
    "mount_offset_m": [
      0,
      0,
      0.0
    ]
  },
  {
    "name": "FM160-EAU",
    "aliases": [],
    "rf_anchor_names": [
      "rf_anchor_0_FM160-EAU",
      "rf_anchor_1_FM160-EAU",
      "rf_anchor_2_FM160-EAU",
      "rf_anchor_3_FM160-EAU"
    ],
    "mount_offset_m": [
      0,
      0,
      0.0
    ]
  },
  {
    "name": "FM160-NA",
    "aliases": [],
    "rf_anchor_names": [
      "rf_anchor_0_FM160-NA",
      "rf_anchor_1_FM160-NA",
      "rf_anchor_2_FM160-NA",
      "rf_anchor_3_FM160-NA"
    ],
    "mount_offset_m": [
      0,
      0,
      0.0
    ]
  },
  {
    "name": "FM650-CN",
    "aliases": [],
    "rf_anchor_names": [
      "rf_anchor_0_FM650-CN",
      "rf_anchor_1_FM650-CN",
      "rf_anchor_2_FM650-CN",
      "rf_anchor_3_FM650-CN"
    ],
    "mount_offset_m": [
      0,
      0,
      0.0
    ]
  },
  {
    "name": "FM170-EAU",
    "aliases": [],
    "rf_anchor_names": [
      "rf_anchor_0_FM170-EAU",
      "rf_anchor_1_FM170-EAU",
      "rf_anchor_2_FM170-EAU",
      "rf_anchor_3_FM170-EAU"
    ],
    "mount_offset_m": [
      0,
      0,
      0.0
    ]
  },
  {
    "name": "SIM8200EA-M2",
    "aliases": [],
    "rf_anchor_names": [
      "rf_anchor_0_SIM8200EA-M2",
      "rf_anchor_1_SIM8200EA-M2",
      "rf_anchor_2_SIM8200EA-M2",
      "rf_anchor_3_SIM8200EA-M2",
      "rf_anchor_4_SIM8200EA-M2",
      "rf_anchor_5_SIM8200EA-M2"
    ],
    "mount_offset_m": [
      0,
      0,
      0.0
    ]
  },
  {
    "name": "SIM8202G-M2",
    "aliases": [],
    "rf_anchor_names": [
      "rf_anchor_0_SIM8202G-M2",
      "rf_anchor_1_SIM8202G-M2",
      "rf_anchor_2_SIM8202G-M2",
      "rf_anchor_3_SIM8202G-M2"
    ],
    "mount_offset_m": [
      0,
      0,
      -0.005
    ]
  },
  {
    "name": "FN990A40",
    "aliases": [],
    "rf_anchor_names": [
      "rf_anchor_0_FN990A40",
      "rf_anchor_1_FN990A40",
      "rf_anchor_2_FN990A40",
      "rf_anchor_3_FN990A40",
      "rf_anchor_4_FN990A40"
    ],
    "mount_offset_m": [
      0,
      0,
      0.0
    ]
  },
  {
    "name": "EM9190",
    "aliases": [],
    "rf_anchor_names": [
      "rf_anchor_0_EM9190",
      "rf_anchor_1_EM9190",
      "rf_anchor_2_EM9190",
      "rf_anchor_3_EM9190"
    ],
    "mount_offset_m": [
      0,
      0,
      0.0
    ]
  },
  {
    "name": "EM9291",
    "aliases": [],
    "rf_anchor_names": [
      "rf_anchor_0_EM9291",
      "rf_anchor_1_EM9291",
      "rf_anchor_2_EM9291",
      "rf_anchor_3_EM9291"
    ],
    "mount_offset_m": [
      0,
      0,
      0.0
    ]
  },
  {
    "name": "FM190W-GL",
    "aliases": [],
    "rf_anchor_names": [
      "rf_anchor_0_FM190W-GL",
      "rf_anchor_1_FM190W-GL",
      "rf_anchor_2_FM190W-GL",
      "rf_anchor_3_FM190W-GL"
    ],
    "mount_offset_m": [
      0,
      0,
      0.0
    ]
  },
  {
    "name": "SIM8380G-M2",
    "aliases": [],
    "rf_anchor_names": [
      "rf_anchor_0_SIM8380G-M2",
      "rf_anchor_1_SIM8380G-M2",
      "rf_anchor_2_SIM8380G-M2",
      "rf_anchor_3_SIM8380G-M2"
    ],
    "mount_offset_m": [
      0,
      0,
      0.0
    ]
  },
  {
    "name": "T99W175",
    "aliases": [],
    "rf_anchor_names": [
      "rf_anchor_0_T99W175",
      "rf_anchor_1_T99W175",
      "rf_anchor_2_T99W175",
      "rf_anchor_3_T99W175"
    ],
    "mount_offset_m": [
      0,
      0,
      -0.005
    ]
  },
  {
    "name": "T99W373",
    "aliases": [],
    "rf_anchor_names": [
      "rf_anchor_0_T99W373",
      "rf_anchor_1_T99W373",
      "rf_anchor_2_T99W373",
      "rf_anchor_3_T99W373"
    ],
    "mount_offset_m": [
      0,
      0,
      -0.005
    ]
  },
  {
    "name": "T99W368",
    "aliases": [],
    "rf_anchor_names": [
      "rf_anchor_0_T99W368",
      "rf_anchor_1_T99W368",
      "rf_anchor_2_T99W368",
      "rf_anchor_3_T99W368"
    ],
    "mount_offset_m": [
      0,
      0,
      -0.005
    ]
  },
  {
    "name": "MT5710-CN",
    "aliases": [],
    "rf_anchor_names": [
      "rf_anchor_0_MT5710-CN",
      "rf_anchor_1_MT5710-CN"
    ],
    "mount_offset_m": [
      0,
      0,
      0.0
    ]
  }
];
const el=id=>document.getElementById(id);
let renderer,scene,camera,controls,base,mixer,fan,power,swap,mode='router',generation=0,ready=false;
let zoom=1,last=performance.now(), current='', visible=true;
const viewer=el('viewer'),loader=new GLTFLoader(),reduced=matchMedia('(prefers-reduced-motion: reduce)');
const $=x=>document.querySelectorAll(x);
const cameraRouter=new THREE.Vector3(.05,.245,.195),targetRouter=new THREE.Vector3(0,.006,.003);
function fit(){
 if(!renderer)return; const w=viewer.clientWidth,h=viewer.clientHeight,ratio=w/h;
 const width=mode==='router'?.238:.074; const height=Math.max(width/ratio,mode==='router'?.173:.055);
 camera.left=-height*ratio/2;camera.right=height*ratio/2;camera.top=height/2;camera.bottom=-height/2;
 camera.zoom=zoom;camera.updateProjectionMatrix();renderer.setSize(w,h,false);
}
function reset(){
 if(!camera)return;zoom=1;
 if(mode==='router'){camera.position.copy(cameraRouter);controls.target.copy(targetRouter);}
 else {const mount=base.getObjectByName('ModemMount');const p=mount.getWorldPosition(new THREE.Vector3());camera.position.copy(p).add(new THREE.Vector3(.025,.13,.068));controls.target.copy(p);}
 controls.update();fit();
}
function setMode(v,doReset=true){
 mode=v;for(const b of $('[data-view]')){b.classList.toggle('selected',b.dataset.view===v);b.setAttribute('aria-pressed',b.dataset.view===v);}
 if(base){
 const root=base.getObjectByName('H5000M_Cutaway');if(root)for(const o of root.children){if(o.name==='ModemMount')continue;o.visible=v==='router';}
 const coax=base.getObjectByName('ActiveModemCoax');if(coax)coax.visible=v==='router';
 }
 if(doReset)reset();else fit();status();
}
let live = false, pwm = null, reported = '', selected = '';
const send = type => parent.postMessage({type}, location.origin);
const fail = () => send('h5-error');

async function loadGLB(loader, name) {
  const res = await fetch('./h5-' + name + '.bin');
  if (!res.ok) throw Error('Missing model');
  const data = res.body.pipeThrough(new DecompressionStream('gzip'));
  return loader.parseAsync(await new Response(data).arrayBuffer(), '');
}
function status() {
  if (fan) {
    fan.paused = !live || !(pwm > 0) || reduced.matches;
    fan.timeScale = pwm / 55;
  }
  if (power) power.paused = !live || reduced.matches;
  const flow = base?.getObjectByName('PowerFlow');
  if (flow) flow.visible = live && mode === 'router';
}
const normalize = name => name.toUpperCase().replace(/[^A-Z0-9]/g,'');
async function selectModel() {
  if (!ready) return;
  const id = normalize(reported);
  const match = modules.find(m => [m.name,...m.aliases].some(n =>
    normalize(n) && (id === normalize(n)||
    ['QUECTEL','FIBOCOM','SIMCOM','TELIT','SIERRAWIRELESS','MEIG','HUAWEI'].some(b => id === b+normalize(n)))));
  const name = selected || match?.name || '';
  if (current === name && generation) return;
  current = name;
  const g = ++generation;
  el('detail').disabled = true;
  const result = await swap(name);
  if (g !== generation || result.stale) return;
  el('detail').disabled = !result.matched;
  el('auto').textContent = match ? '自动 · '+match.name : '自动 · 未匹配';
  setMode(result.matched ? mode : 'router');
  send('h5-ready');
}
window.addEventListener('message', e => {
  if (e.origin !== location.origin || e.source !== parent || e.data?.type !== 'h5-data') return;
  live = e.data.live === true;
  pwm = Number.isFinite(e.data.pwm) ? Math.max(0,Math.min(100,e.data.pwm)) : null;
  reported = String(e.data.model || '');
  status();
  selectModel().catch(fail);
});
function loop(t) {
  requestAnimationFrame(loop);
  if (!visible || document.hidden || t-last < 33) return;
  mixer.update(Math.min(.1,(t-last)/1000));
  last=t;
  controls.update();
  renderer.render(scene,camera);
}
async function start(){
  for (const m of modules) el('model').add(new Option('预览 · '+m.name,m.name));
  el('model').onchange = e => { selected=e.target.value; selectModel().catch(fail); };
  for (const b of $('[data-view]')) b.onclick=()=>setMode(b.dataset.view);
  el('reset').onclick=reset;
  new IntersectionObserver(([e])=>{visible=e.isIntersecting}).observe(viewer);
  send('h5-init');
  window.addEventListener('load',()=>send('h5-init'));
  renderer=new THREE.WebGLRenderer({antialias:true,alpha:true,powerPreference:'low-power'});
  renderer.domElement.addEventListener('webglcontextlost',fail);renderer.setPixelRatio(Math.min(devicePixelRatio,1.75));renderer.outputColorSpace=THREE.SRGBColorSpace;
  renderer.toneMapping=THREE.ACESFilmicToneMapping;renderer.toneMappingExposure=1.06;
  renderer.setClearColor(0,0);viewer.appendChild(renderer.domElement);
  scene=new THREE.Scene();const pmrem=new THREE.PMREMGenerator(renderer);const room=new RoomEnvironment();scene.environment=pmrem.fromScene(room,.04).texture;room.dispose();pmrem.dispose();
  scene.add(new THREE.HemisphereLight(0xf4f8ff,0x6a7079,2.0));const key=new THREE.DirectionalLight(0xffffff,2.3);key.position.set(-.3,.6,.4);scene.add(key);const fill=new THREE.DirectionalLight(0xb4d5ff,1.1);fill.position.set(.3,.2,-.25);scene.add(fill);
  camera=new THREE.OrthographicCamera(-.12,.12,.09,-.09,.001,3);controls=new OrbitControls(camera,renderer.domElement);controls.enableDamping=true;controls.dampingFactor=.10;controls.minZoom=.45;controls.maxZoom=3.5;controls.autoRotateSpeed=.8;
  const model=await loadGLB(loader, 'H5000M-modular-base');base=model.scene;scene.add(base);mixer=new THREE.AnimationMixer(base);
  const fa=THREE.AnimationClip.findByName(model.animations,'FanRotation'),pa=THREE.AnimationClip.findByName(model.animations,'PowerFlow');
  if(fa){fan=mixer.clipAction(fa);fan.play();}if(pa){power=mixer.clipAction(pa);power.play();}

  swap=makeModemSwitcher(base,{modules});
  new ResizeObserver(fit).observe(viewer);
  reset();
  ready=true;
  await selectModel();
  requestAnimationFrame(loop);
}
start().catch(fail);
