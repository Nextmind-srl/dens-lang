package webserver

const loginPageHTML = `<!doctype html><html lang="it"><head><meta charset="utf-8"><title>Dens Login</title>
<style>body{margin:0;min-height:100vh;display:flex;align-items:center;justify-content:center;background:#0f172a;color:#e2e8f0;font-family:'Segoe UI',system-ui,sans-serif;}
.box{background:#1e293b;border:1px solid #334155;border-radius:14px;padding:28px;width:340px;box-shadow:0 20px 50px rgba(0,0,0,.5);}
h1{margin:0 0 6px;font-size:20px;color:#38bdf8;} p{margin:0 0 18px;font-size:12.5px;color:#94a3b8;}
input{width:100%;box-sizing:border-box;padding:10px;margin-bottom:12px;border-radius:8px;border:1px solid #475569;background:#0b1220;color:#fff;}
button{width:100%;padding:10px;border:none;border-radius:8px;background:#0284c7;color:#fff;font-weight:700;cursor:pointer;}</style></head>
<body><form class="box" method="POST" action="/login"><h1>⚡ Dens Server</h1><p>Accesso Produzione (Cookie HMAC HttpOnly)</p>
<input name="user" placeholder="Utente (admin / editor / viewer)" required/>
<input name="pass" type="password" placeholder="Password" required/>
<button type="submit">Accedi</button></form></body></html>`

const adminConsoleHTML = `<!doctype html><html lang="it"><head><meta charset="utf-8"><title>Dens Server — DEV Console</title>
<style>
  *{box-sizing:border-box;} body{margin:0;background:#0b1220;color:#e2e8f0;font-family:'Segoe UI',system-ui,sans-serif;}
  header{background:#111827;border-bottom:1px solid #1f2937;padding:14px 24px;display:flex;align-items:center;justify-content:space-between;}
  header h1{margin:0;font-size:18px;color:#38bdf8;} .badge{background:#1e293b;color:#7dd3fc;padding:4px 10px;border-radius:99px;font-size:12px;font-weight:700;}
  .wrap{max-width:1280px;margin:20px auto;padding:0 20px;display:grid;grid-template-columns:1.1fr 1fr;gap:18px;}
  .card{background:#111827;border:1px solid #1f2937;border-radius:12px;padding:16px;}
  .card h2{margin:0 0 12px;font-size:15px;color:#f8fafc;display:flex;justify-content:space-between;align-items:center;}
  .apps{display:grid;grid-template-columns:repeat(auto-fill,minmax(220px,1fr));gap:10px;margin-bottom:14px;}
  .app-card{background:#0f172a;border:1px solid #334155;border-radius:10px;padding:12px;text-decoration:none;color:#e2e8f0;display:block;transition:border-color .15s;}
  .app-card:hover{border-color:#38bdf8;}
  .app-card b{color:#38bdf8;font-size:14px;} .app-card small{display:block;color:#94a3b8;font-size:11.5px;margin-top:4px;}
  textarea{width:100%;height:260px;background:#020617;color:#a5f3fc;border:1px solid #334155;border-radius:8px;padding:10px;font-family:ui-monospace,Consolas,monospace;font-size:12px;}
  select,input{background:#0f172a;color:#fff;border:1px solid #334155;border-radius:7px;padding:6px 10px;font-size:12.5px;}
  button{background:#0284c7;color:#fff;border:none;border-radius:7px;padding:7px 13px;font-weight:700;cursor:pointer;font-size:12.5px;}
  .btn-ok{background:#059669;} table{width:100%;border-collapse:collapse;font-size:12px;} th,td{text-align:left;padding:6px 8px;border-bottom:1px solid #1f2937;}
  .ok{color:#4ade80;font-weight:700;} .err{color:#f87171;font-weight:700;}
</style></head><body>
<header>
  <h1>⚡ Dens Application Server (.dens) — DEV Console</h1>
  <div style="display:flex;gap:8px;align-items:center;">
    <span id="dbBadge" class="badge">SQLite: —</span>
    <span class="badge" style="background:#065f46;color:#6ee7b7;">Universal Pure Go</span>
  </div>
</header>
<div class="wrap">
  <div class="card">
    <h2>1. WebApp Attive (.dens) <button onclick="refresh()">↻ Aggiorna</button></h2>
    <div id="appsGrid" class="apps"></div>
    <h2>2. Editor Live (.dens) + Deploy a Caldo</h2>
    <div style="display:flex;gap:8px;margin-bottom:8px;">
      <select id="modSel" onchange="loadEd()" style="flex:1;"></select>
      <button class="btn-ok" onclick="deployEd()">🚀 Verifica & Deploy</button>
    </div>
    <textarea id="edBox"></textarea>
    <div id="edMsg" style="margin-top:6px;font-size:12px;"></div>
  </div>
  <div style="display:flex;flex-direction:column;gap:18px;">
    <div class="card">
      <h2>3. Risultati Security Gate & VERIFY</h2>
      <div id="verBox" style="font-size:12px;display:flex;flex-direction:column;gap:4px;"></div>
    </div>
    <div class="card">
      <h2>4. Audit Trail Live</h2>
      <table><thead><tr><th>Ora</th><th>Modulo</th><th>Azione</th><th>Ruolo</th><th>HTTP</th><th>µs</th></tr></thead>
      <tbody id="audBody"></tbody></table>
    </div>
  </div>
</div>
<script>
let ST={};
async function refresh(){
  const r=await fetch('/_admin/state'); ST=await r.json();
  document.getElementById('dbBadge').textContent='SQLite: '+(ST.db_rows||0)+' record';
  const grid=document.getElementById('appsGrid'), sel=document.getElementById('modSel'), prev=sel.value;
  grid.innerHTML=''; sel.innerHTML='';
  for(const k of (ST.module_names||[])){
    const m=ST.modules[k];
    const okCnt=(m.verify_results||[]).filter(v=>v.passed).length;
    grid.innerHTML+='<a class="app-card" href="/app/'+k+'"><b>⚡ '+(m.title||k)+'</b><small>'+m.file_name+' · '+okCnt+'/'+(m.verify_results||[]).length+' VERIFY OK</small></a>';
    sel.innerHTML+='<option value="'+k+'">'+k+' ('+m.file_name+')</option>';
  }
  if(prev && ST.modules[prev]) sel.value=prev;
  loadEd();
  document.getElementById('audBody').innerHTML=(ST.audit||[]).slice(0,12).map(a=>
    '<tr><td>'+a.timestamp+'</td><td>'+a.module+'</td><td>'+a.action+'</td><td>'+a.role+'</td><td class="'+(a.status<400?'ok':'err')+'">'+a.status+'</td><td>'+a.latency_us+'</td></tr>'
  ).join('')||'<tr><td colspan="6" style="color:#64748b;">Nessuna chiamata registrata</td></tr>';
}
function loadEd(){
  const m=(ST.modules||{})[document.getElementById('modSel').value];
  if(!m) return;
  document.getElementById('edBox').value=m.source||'';
  document.getElementById('verBox').innerHTML=(m.verify_results||[]).map(v=>
    '<div><span class="'+(v.passed?'ok':'err')+'">'+(v.passed?'✓ PASS':'✕ FAIL')+'</span> <code>'+v.raw+'</code></div>'
  ).join('')||'<span style="color:#64748b;">Nessun test VERIFY</span>';
}
async function deployEd(){
  const m=(ST.modules||{})[document.getElementById('modSel').value];
  const r=await fetch('/_admin/deploy',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({file_name:m?m.file_name:'custom.dens',source:document.getElementById('edBox').value})});
  const j=await r.json();
  document.getElementById('edMsg').innerHTML=r.ok?'<span class="ok">✅ Deploy attivato live!</span>':'<span class="err">❌ '+(j.error||'Errore')+'</span>';
  if(r.ok) refresh();
}
refresh();
</script></body></html>`

const appRendererHTML = `<!doctype html><html lang="it"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>Dens WebApp</title>
<style>
  :root{--bg:#f8fafc;--card:#fff;--fg:#0f172a;--muted:#64748b;--border:#e2e8f0;--accent:#0284c7;--danger:#dc2626;}
  body.dark{--bg:#0b1220;--card:#111827;--fg:#f1f5f9;--muted:#94a3b8;--border:#1f2937;}
  *{box-sizing:border-box;} body{margin:0;background:var(--bg);color:var(--fg);font-family:'Segoe UI',system-ui,sans-serif;}
  nav{background:var(--card);border-bottom:1px solid var(--border);padding:12px 22px;display:flex;align-items:center;justify-content:space-between;gap:12px;flex-wrap:wrap;}
  .brand{font-weight:800;font-size:16px;color:var(--accent);text-decoration:none;}
  .pills{display:flex;gap:6px;flex-wrap:wrap;}
  .pill{padding:5px 11px;border-radius:99px;font-size:12px;text-decoration:none;color:var(--fg);border:1px solid var(--border);}
  .pill.active{background:var(--accent);color:#fff;border-color:var(--accent);}
  .wrap{max-width:1180px;margin:20px auto;padding:0 18px;}
  .hero{background:linear-gradient(135deg,var(--accent),#1e293b);color:#fff;padding:22px 24px;border-radius:14px;margin-bottom:18px;}
  .hero h1{margin:0 0 4px;font-size:24px;} .hero p{margin:0;opacity:.9;font-size:13.5px;}
  .tabs{display:flex;gap:8px;margin-bottom:16px;flex-wrap:wrap;}
  .tab{padding:8px 15px;border-radius:9px;border:1px solid var(--border);background:var(--card);color:var(--fg);cursor:pointer;font-weight:700;font-size:13px;}
  .tab.active{background:var(--accent);color:#fff;border-color:var(--accent);}
  .card{background:var(--card);border:1px solid var(--border);border-radius:12px;padding:18px;margin-bottom:16px;}
  .card-hdr{display:flex;justify-content:space-between;align-items:center;margin-bottom:12px;gap:10px;flex-wrap:wrap;}
  .card-hdr h2{margin:0;font-size:16px;}
  button{background:var(--accent);color:#fff;border:none;border-radius:8px;padding:8px 14px;font-weight:700;cursor:pointer;font-size:12.5px;}
  .btn-ghost{background:transparent;color:var(--fg);border:1px solid var(--border);}
  .btn-danger{background:var(--danger);}
  .btn-sm{padding:4px 9px;font-size:11.5px;}
  .field{margin-bottom:11px;} .field label{display:block;font-size:12px;font-weight:700;color:var(--muted);margin-bottom:4px;}
  input,select{width:100%;padding:8px 10px;border-radius:8px;border:1px solid var(--border);background:var(--bg);color:var(--fg);font-size:13px;}
  table{width:100%;border-collapse:collapse;font-size:13px;} th,td{padding:9px 10px;border-bottom:1px solid var(--border);text-align:left;}
  .badge{padding:3px 9px;border-radius:99px;font-size:11.5px;font-weight:700;background:rgba(2,132,199,.15);color:var(--accent);}
  .kanban{display:grid;grid-template-columns:repeat(auto-fit,minmax(220px,1fr));gap:12px;}
  .k-col{background:var(--bg);border:1px solid var(--border);border-radius:10px;padding:10px;}
  .k-col h3{margin:0 0 10px;font-size:13px;display:flex;justify-content:space-between;}
  .k-card{background:var(--card);border:1px solid var(--border);border-radius:8px;padding:10px;margin-bottom:8px;}
  .res-box{display:none;margin-top:14px;padding:14px;border-radius:10px;background:var(--bg);border:1px solid var(--border);}
  .res-box.show{display:block;} .res-box.err{border-color:var(--danger);}
  .res-grid{display:grid;grid-template-columns:repeat(auto-fit,minmax(160px,1fr));gap:10px;margin-top:10px;}
  .res-item{background:var(--card);border:1px solid var(--border);border-radius:8px;padding:10px;}
  .res-k{font-size:11px;color:var(--muted);text-transform:uppercase;font-weight:700;}
  .res-v{font-size:14px;font-weight:700;margin-top:3px;word-break:break-word;}
  #modalBg{display:none;position:fixed;inset:0;background:rgba(0,0,0,.6);align-items:center;justify-content:center;z-index:5000;}
  .modal{background:var(--card);border:1px solid var(--border);border-radius:12px;padding:20px;width:440px;max-width:94vw;max-height:90vh;overflow-y:auto;}
  #toast{position:fixed;bottom:20px;left:50%;transform:translateX(-50%);background:#059669;color:#fff;padding:9px 18px;border-radius:99px;font-size:13px;font-weight:700;display:none;z-index:9999;}
</style></head><body>
<nav>
  <a id="admLnk" class="brand" href="/">⚡ Dens Console</a>
  <div id="navPills" class="pills"></div>
  <div id="roleBox" style="display:flex;align-items:center;gap:6px;font-size:12.5px;">
    Ruolo: <select id="roleSel" style="width:auto;" onchange="renderAll()"><option>Admin</option><option>Contributor</option><option>Viewer</option><option>Guest</option></select>
  </div>
</nav>
<div class="wrap">
  <div class="hero"><h1 id="appT">Caricamento...</h1><p id="appS"></p></div>
  <div id="tabsBar" class="tabs"></div>
  <div id="appBody"></div>
</div>
<div id="modalBg"><div class="modal"><h2 id="modTitle" style="margin-top:0;">Record</h2><form id="crudForm" onsubmit="saveCrud(event)"></form></div></div>
<div id="toast"></div>
<script>
const MOD_NAME=decodeURIComponent(location.pathname.replace(/^\/app\//,'').split('/')[0]);
let MOD=null, ACTIVE_TAB=0, CUR_ENT=null, EDIT_ITEM=null;
function role(){ const s=document.getElementById('roleSel'); return s?s.value:'Viewer'; }
function toast(msg,ok=true){ const t=document.getElementById('toast'); t.textContent=msg; t.style.background=ok?'#059669':'#dc2626'; t.style.display='block'; setTimeout(()=>t.style.display='none',2600); }

function readFileAsObj(file){
  return new Promise((resolve,reject)=>{
    const isTxt=(file.type&&(file.type.startsWith('text/')||file.type.includes('json')||file.type.includes('xml')))||/\.(txt|csv|json|md|xml|html|dens|go|js|log)$/i.test(file.name);
    const r=new FileReader(); r.onerror=()=>reject('Errore lettura file');
    r.onload=()=>{
      const b64=String(r.result||'').split(',')[1]||'';
      const out={name:file.name,mime:file.type||'application/octet-stream',size:file.size,base64:b64};
      if(isTxt){ const r2=new FileReader(); r2.onload=()=>{out.text=String(r2.result||'');resolve(out);}; r2.readAsText(file); }
      else resolve(out);
    };
    r.readAsDataURL(file);
  });
}

async function init(){
  const r=await fetch('/_app/meta'); const st=await r.json();
  MOD=(st.modules||{})[MOD_NAME];
  if(st.prod_mode){
    const a=document.getElementById('admLnk'); a.textContent='⚡ '+(MOD?.title||MOD_NAME); a.href='#';
    document.getElementById('roleBox').innerHTML='<span>👤 '+(st.user?.name||'Utente')+' ('+(st.user?.role||'')+')</span> <a class="pill" href="/logout">Esci</a>';
  }
  if(!st.single_app){
    document.getElementById('navPills').innerHTML=Object.keys(st.modules||{}).sort().map(k=>'<a class="pill '+(k===MOD_NAME?'active':'')+'" href="/app/'+k+'">'+k+'</a>').join('');
  }
  if(!MOD){ document.getElementById('appT').textContent='Modulo non trovato: '+MOD_NAME; return; }
  if(MOD.theme==='dark') document.body.classList.add('dark');
  if(MOD.accent) document.documentElement.style.setProperty('--accent',MOD.accent);
  document.getElementById('appT').textContent=MOD.title||MOD.name;
  document.getElementById('appS').textContent=(MOD.subtitle||'')+' · '+MOD.file_name+' · '+(MOD.verify_results||[]).length+' test VERIFY OK';
  await renderAll();
}

async function renderAll(){
  const ws=MOD.widgets||[];
  const tb=document.getElementById('tabsBar'), body=document.getElementById('appBody');
  if(ws.length>1){
    tb.innerHTML=ws.map((w,i)=>'<button class="tab '+(i===ACTIVE_TAB?'active':'')+'" onclick="ACTIVE_TAB='+i+';renderAll()">'+w.title+'</button>').join('');
  } else tb.innerHTML='';
  body.innerHTML='';
  const w=ws[ACTIVE_TAB]; if(!w) return;
  if(w.kind==='action') renderTool(body, w);
  else if(w.kind==='table' || w.kind==='kanban' || w.kind==='cards') await renderEntityView(body, w);
}

function renderTool(root, w){
  const [method,path]=(w.call||'POST /api').split(' ');
  const specs=w.field_specs&&w.field_specs.length?w.field_specs:[{name:'text',type:'str'}];
  const cid='tl_'+ACTIVE_TAB;
  const fHTML=specs.map(fs=>{
    const id=cid+'_'+fs.name;
    if(fs.type==='file'){
      return '<div class="field"><label>📎 '+fs.name+' (PDF, Immagine, TXT, CSV)</label>'+
        '<div style="border:2px dashed var(--border);border-radius:10px;padding:14px;text-align:center;cursor:pointer;background:var(--bg);" onclick="document.getElementById(\''+id+'\').click()" ondragover="event.preventDefault()" ondrop="event.preventDefault();const fi=document.getElementById(\''+id+'\');fi.files=event.dataTransfer.files;fi.dispatchEvent(new Event(\'change\'))">'+
        '<input type="file" id="'+id+'" style="display:none" onchange="const f=this.files[0];document.getElementById(\''+id+'_l\').textContent=f?(\'✅ \'+f.name+\' (\'+Math.max(1,Math.round(f.size/1024))+\' KB)\'):\'Trascina un file qui o clicca\'"/>'+
        '<div id="'+id+'_l" style="font-size:13px;color:var(--muted);font-weight:600;">📂 Trascina un file qui o clicca per scegliere...</div></div></div>';
    }
    if(fs.type==='enum' && fs.enum_values){
      return '<div class="field"><label>'+fs.name+'</label><select id="'+id+'">'+fs.enum_values.map(v=>'<option>'+v+'</option>').join('')+'</select></div>';
    }
    if(fs.type==='num') return '<div class="field"><label>'+fs.name+'</label><input type="number" step="any" id="'+id+'"/></div>';
    if(fs.type==='date') return '<div class="field"><label>'+fs.name+'</label><input type="date" id="'+id+'"/></div>';
    return '<div class="field"><label>'+fs.name+'</label><input id="'+id+'" placeholder="Inserisci '+fs.name+'..."/></div>';
  }).join('');
  root.innerHTML='<div class="card"><div class="card-hdr"><h2>'+w.title+'</h2><span class="badge">'+method+' '+path+'</span></div>'+fHTML+
    '<button id="'+cid+'_btn" onclick=\'runTool("'+method+'","'+path+'",'+JSON.stringify(specs)+',"'+cid+'")\'>▶ Esegui</button><div id="'+cid+'_out" class="res-box"></div></div>';
}

async function runTool(method,path,specs,cid){
  const btn=document.getElementById(cid+'_btn'), box=document.getElementById(cid+'_out');
  btn.disabled=true; btn.textContent='⏳ Elaborazione...'; box.className='res-box show'; box.innerHTML='⏳ Elaborazione in corso...';
  try{
    const payload={};
    for(const fs of specs){
      const el=document.getElementById(cid+'_'+fs.name); if(!el) continue;
      if(fs.type==='file') payload[fs.name]=(el.files&&el.files[0])?await readFileAsObj(el.files[0]):'';
      else payload[fs.name]=(fs.type==='num'&&el.value!=='')?Number(el.value):el.value;
    }
    const r=await fetch(path,{method,headers:{'X-Role':role(),'Content-Type':'application/json'},body:JSON.stringify(payload)});
    const j=await r.json();
    box.className='res-box show '+(r.ok?'':'err');
    if(!r.ok){ box.innerHTML='<b style="color:var(--danger);">❌ HTTP '+r.status+': '+(j.reason||j.error)+'</b>'; return; }
    let dl='';
    if(j.mime&&j.result) dl='<a download="'+(j.filename||'file.bin')+'" href="data:'+j.mime+';base64,'+j.result+'" style="background:#059669;color:#fff;padding:6px 13px;border-radius:7px;text-decoration:none;font-weight:700;font-size:12.5px;">📥 Scarica '+(j.filename||'file')+'</a>';
    let items='';
    for(const [k,v] of Object.entries(j)){
      if(k==='result'&&j.mime) continue;
      if(Array.isArray(v)) items+='<div class="res-item" style="grid-column:1/-1;"><div class="res-k">'+k+' ('+v.length+')</div><div class="res-v" style="font-size:13px;font-weight:500;">'+v.join(' · ')+'</div></div>';
      else{
        const s=String(v).replace(/&/g,'&amp;').replace(/</g,'&lt;');
        items+='<div class="res-item"'+(s.length>90||s.includes('\n')?' style="grid-column:1/-1;"':'')+'><div class="res-k">'+k+'</div><div class="res-v" style="white-space:pre-wrap;font-weight:'+(s.length>90?'500':'700')+';">'+s+'</div></div>';
      }
    }
    box.innerHTML='<div style="display:flex;justify-content:space-between;align-items:center;"><span class="badge">✓ HTTP '+r.status+' OK</span>'+dl+'</div><div class="res-grid">'+items+'</div>';
  } finally { btn.disabled=false; btn.textContent='▶ Esegui'; }
}

async function renderEntityView(root, w){
  const ent=(MOD.entities||{})[w.from]; if(!ent) return;
  const eps=MOD.endpoints||[];
  const epL=eps.find(e=>e.op==='list'&&e.target===w.from), epI=eps.find(e=>e.op==='insert'&&e.target===w.from),
        epU=eps.find(e=>e.op==='update'&&e.target===w.from), epD=eps.find(e=>e.op==='delete'&&e.target===w.from);
  const r=await fetch(epL.path,{headers:{'X-Role':role()}}); const d=await r.json();
  if(!r.ok){ root.innerHTML='<div class="card"><h2>'+w.title+'</h2><p style="color:var(--danger);">HTTP '+r.status+' — '+(d.reason||d.error)+'</p></div>'; return; }
  const items=d.items||[];
  window._EC={ent,epL,epI,epU,epD};
  if(w.kind==='kanban'){
    const gf=ent.fields.find(f=>f.name===w.group_by)||ent.fields.find(f=>f.type==='enum');
    const cols=gf?.enum_values||['Default'];
    const cHTML=cols.map(cv=>{
      const ci=items.filter(it=>String(it[gf.name])===cv);
      const cards=ci.map(it=>{
        const mv=cols.filter(x=>x!==cv).map(x=>'<button class="btn-sm btn-ghost" onclick=\'moveK('+JSON.stringify(it)+',"'+gf.name+'","'+x+'")\'>→ '+x+'</button>').join(' ');
        return '<div class="k-card"><b>'+(it[ent.fields[0].name]||'#'+it.id)+'</b><div style="font-size:12px;color:var(--muted);margin:4px 0;">'+
          ent.fields.slice(1).filter(f=>f.name!==gf.name).map(f=>f.name+': '+(it[f.name]??'')).join(' · ')+'</div><div style="display:flex;gap:4px;flex-wrap:wrap;margin-top:6px;">'+mv+'</div></div>';
      }).join('')||'<div style="font-size:12px;color:var(--muted);">Vuoto</div>';
      return '<div class="k-col"><h3><span>'+cv+'</span><span class="badge">'+ci.length+'</span></h3>'+cards+'</div>';
    }).join('');
    root.innerHTML='<div class="card"><div class="card-hdr"><h2>'+w.title+'</h2>'+(epI?'<button onclick="openM(null)">+ Nuovo '+ent.name+'</button>':'')+'</div><div class="kanban">'+cHTML+'</div></div>';
    return;
  }
  const rows=items.map(it=>{
    const tds=ent.fields.map(f=>{
      const v=it[f.name]??'';
      if(f.type==='file'&&v&&typeof v==='object'&&v.base64) return '<td><a class="badge" download="'+(v.name||'file')+'" href="data:'+(v.mime||'application/octet-stream')+';base64,'+v.base64+'">📎 '+(v.name||'file')+'</a></td>';
      if(f.type==='enum') return '<td><span class="badge">'+v+'</span></td>';
      return '<td>'+v+'</td>';
    }).join('');
    return '<tr><td><b>#'+it.id+'</b></td>'+tds+'<td>'+(epU?'<button class="btn-sm btn-ghost" onclick=\'openM('+JSON.stringify(it)+')\'>Modifica</button> ':'')+(epD?'<button class="btn-sm btn-danger" onclick="delRec('+it.id+')">Elimina</button>':'')+'</td></tr>';
  }).join('')||'<tr><td colspan="'+(ent.fields.length+2)+'" style="text-align:center;color:var(--muted);">Nessun record</td></tr>';
  root.innerHTML='<div class="card"><div class="card-hdr"><h2>'+w.title+' ('+items.length+')</h2>'+(epI?'<button onclick="openM(null)">+ Nuovo '+ent.name+'</button>':'')+'</div><div style="overflow-x:auto;"><table><thead><tr><th>ID</th>'+ent.fields.map(f=>'<th>'+f.name+'</th>').join('')+'<th>Azioni</th></tr></thead><tbody>'+rows+'</tbody></table></div></div>';
}

function openM(item){
  CUR_ENT=window._EC; EDIT_ITEM=item;
  document.getElementById('modTitle').textContent=item?('Modifica #'+item.id):('Nuovo '+CUR_ENT.ent.name);
  document.getElementById('crudForm').innerHTML=CUR_ENT.ent.fields.map(f=>{
    const v=item?(item[f.name]??''):'';
    let inp='';
    if(f.type==='enum') inp='<select name="'+f.name+'">'+f.enum_values.map(ev=>'<option '+(v===ev?'selected':'')+'>'+ev+'</option>').join('')+'</select>';
    else if(f.type==='file') inp='<input type="file" name="'+f.name+'" '+(item?'':'required')+'/>';
    else if(f.type==='date') inp='<input type="date" name="'+f.name+'" value="'+v+'" required/>';
    else if(f.type==='num') inp='<input type="number" step="any" name="'+f.name+'" value="'+v+'" required/>';
    else inp='<input name="'+f.name+'" value="'+String(v).replace(/"/g,'&quot;')+'" required/>';
    return '<div class="field"><label>'+f.name+'</label>'+inp+'</div>';
  }).join('')+'<div style="display:flex;gap:8px;justify-content:flex-end;margin-top:14px;"><button type="button" class="btn-ghost" onclick="document.getElementById(\'modalBg\').style.display=\'none\'">Annulla</button><button type="submit">Salva</button></div>';
  document.getElementById('modalBg').style.display='flex';
}
async function saveCrud(e){
  e.preventDefault(); const body={};
  for(const f of CUR_ENT.ent.fields){
    const el=e.target.elements[f.name];
    if(f.type==='file') body[f.name]=(el.files&&el.files[0])?await readFileAsObj(el.files[0]):(EDIT_ITEM?EDIT_ITEM[f.name]:'');
    else body[f.name]=(f.type==='num'&&el.value!=='')?Number(el.value):el.value;
  }
  const ep=EDIT_ITEM?CUR_ENT.epU:CUR_ENT.epI;
  const path=EDIT_ITEM?ep.path.replace(':id',EDIT_ITEM.id):ep.path;
  const r=await fetch(path,{method:ep.method,headers:{'X-Role':role(),'Content-Type':'application/json'},body:JSON.stringify(body)});
  const j=await r.json();
  if(!r.ok){ toast('HTTP '+r.status+': '+(j.reason||j.error),false); return; }
  toast('Salvato su SQLite!'); document.getElementById('modalBg').style.display='none'; renderAll();
}
async function moveK(item,field,nv){
  const body={}; for(const f of window._EC.ent.fields) body[f.name]=(f.name===field)?nv:item[f.name];
  const r=await fetch(window._EC.epU.path.replace(':id',item.id),{method:'PUT',headers:{'X-Role':role(),'Content-Type':'application/json'},body:JSON.stringify(body)});
  const j=await r.json();
  if(!r.ok){ toast('HTTP '+r.status+': '+(j.reason||j.error),false); return; }
  toast('Stato aggiornato → '+nv); renderAll();
}
async function delRec(id){
  const r=await fetch(window._EC.epD.path.replace(':id',id),{method:'DELETE',headers:{'X-Role':role()}});
  if(!r.ok){ toast('Errore eliminazione',false); return; }
  toast('Eliminato #'+id); renderAll();
}
init();
</script></body></html>`

const chatbotWidgetHTML = `
<style>
  #dn-fab{position:fixed;bottom:22px;right:22px;width:58px;height:58px;border-radius:50%;background:linear-gradient(135deg,#0284c7,#7c3aed);color:#fff;border:none;font-size:24px;cursor:pointer;box-shadow:0 8px 28px rgba(2,132,199,.45);z-index:9990;display:flex;align-items:center;justify-content:center;}
  #dn-badge{position:absolute;top:-4px;right:-4px;background:#dc2626;color:#fff;font-size:11px;font-weight:800;min-width:20px;height:20px;border-radius:99px;display:none;align-items:center;justify-content:center;padding:0 5px;border:2px solid #0f172a;}
  #dn-drw{position:fixed;bottom:90px;right:22px;width:430px;max-width:calc(100vw - 32px);height:610px;max-height:calc(100vh - 115px);background:#0f172a;color:#e2e8f0;border:1px solid #334155;border-radius:14px;box-shadow:0 20px 60px rgba(0,0,0,.55);z-index:9991;display:none;flex-direction:column;overflow:hidden;font-family:'Segoe UI',system-ui,sans-serif;}
  #dn-drw.open{display:flex;}
  .dn-hdr{background:#1e293b;padding:12px 14px;border-bottom:1px solid #334155;display:flex;flex-direction:column;gap:8px;}
  .dn-hdr-top{display:flex;justify-content:space-between;align-items:center;}
  .dn-hdr-btn{background:#334155;color:#e2e8f0;border:none;border-radius:6px;padding:4px 8px;font-size:12px;cursor:pointer;}
  #dn-msgs{flex:1;overflow-y:auto;padding:12px;display:flex;flex-direction:column;gap:10px;font-size:13px;}
  .dn-m{padding:10px 12px;border-radius:10px;line-height:1.45;max-width:95%;}
  .dn-m.u{align-self:flex-end;background:#0284c7;color:#fff;}
  .dn-m.a{align-self:flex-start;background:#1e293b;border:1px solid #334155;width:96%;}
  .dn-foot{background:#1e293b;border-top:1px solid #334155;padding:10px 12px;display:flex;gap:6px;align-items:flex-end;}
  .dn-foot textarea{flex:1;height:48px;resize:none;background:#0b1220;color:#fff;border:1px solid #475569;border-radius:8px;padding:8px;font-size:12.5px;}
  .dn-dot{width:8px;height:8px;border-radius:50%;background:#22c55e;display:inline-block;margin-right:5px;animation:dnP 1s infinite;}
  @keyframes dnP{0%,100%{opacity:1}50%{opacity:.3}}
  .dn-bar{height:5px;background:#0b1220;border-radius:99px;overflow:hidden;position:relative;margin:6px 0;}
  .dn-bar::after{content:'';position:absolute;inset:0;width:42%;background:linear-gradient(90deg,#0284c7,#38bdf8,#a855f7);animation:dnS 1.2s ease-in-out infinite;}
  @keyframes dnS{0%{transform:translateX(-110%)}100%{transform:translateX(260%)}}
  .dn-log{background:#0b1220;border-radius:6px;padding:6px 8px;font-size:11px;font-family:ui-monospace,Consolas,monospace;max-height:86px;overflow-y:auto;}
  .dn-prev{background:#020617;border:1px solid #334155;border-radius:6px;padding:6px 8px;font-size:10.5px;color:#93c5fd;font-family:ui-monospace,Consolas,monospace;margin-top:6px;white-space:pre-wrap;display:none;}
</style>
<button id="dn-fab" title="Dens AI Copilot" onclick="dnToggle()">🤖<span id="dn-badge">0</span></button>
<div id="dn-drw">
  <div class="dn-hdr">
    <div class="dn-hdr-top"><b style="color:#38bdf8;">⚡ Dens AI Copilot (.dens)</b>
      <div style="display:flex;gap:5px;"><button class="dn-hdr-btn" onclick="dnKeyToggle()">🔑</button><button class="dn-hdr-btn" onclick="dnModels()">↻</button><button class="dn-hdr-btn" onclick="dnToggle()">✕</button></div>
    </div>
    <div style="display:flex;gap:6px;"><select id="dn-mdl" style="flex:1;background:#0b1220;color:#fff;border:1px solid #475569;border-radius:6px;padding:4px;font-size:11.5px;"></select></div>
  </div>
  <div id="dn-keybar" style="display:none;padding:8px 12px;background:#1e293b;border-bottom:1px solid #334155;gap:6px;">
    <input id="dn-keyin" type="password" placeholder="Incolla Gemini API Key..." style="flex:1;background:#0b1220;color:#fff;border:1px solid #475569;border-radius:6px;padding:5px;"/>
    <button class="dn-hdr-btn" style="background:#059669;" onclick="dnSaveKey()">Salva</button>
  </div>
  <div id="dn-msgs"><div class="dn-m a">Ciao! Sono il <b>Dens AI Copilot</b>. Modifico in diretta questa app <code>.dens</code>, creo nuove WebApp, leggo allegati/screenshot (<b>Ctrl+V</b>) e monitoro gli errori.</div></div>
  <div id="dn-atts" style="padding:0 12px 4px;display:flex;gap:5px;flex-wrap:wrap;font-size:11px;"></div>
  <div class="dn-foot">
    <input id="dn-fin" type="file" multiple style="display:none" onchange="dnFiles(this.files)"/>
    <button class="dn-hdr-btn" style="padding:9px;" onclick="document.getElementById('dn-fin').click()">📎</button>
    <textarea id="dn-in" placeholder="Chiedi modifica o nuova app .dens (Invio per inviare, Ctrl+V per screenshot)..." onkeydown="if(event.key==='Enter'&&!event.shiftKey){event.preventDefault();dnSend();}"></textarea>
    <button id="dn-sbtn" style="background:#059669;color:#fff;border:none;border-radius:8px;padding:9px 12px;font-weight:700;cursor:pointer;" onclick="dnSend()">Invia</button>
    <button id="dn-xbtn" style="display:none;background:#dc2626;color:#fff;border:none;border-radius:8px;padding:9px 10px;font-weight:700;cursor:pointer;" onclick="if(window._dnAb)window._dnAb.abort()">⏹</button>
  </div>
</div>
<script>
(function(){
  const mm=location.pathname.match(/^\/app\/([^/]+)/), CUR=mm?decodeURIComponent(mm[1]):'';
  let ATTS=[];
  window.dnToggle=()=>document.getElementById('dn-drw').classList.toggle('open');
  window.dnKeyToggle=()=>{const b=document.getElementById('dn-keybar');b.style.display=b.style.display==='flex'?'none':'flex';};
  window.dnSaveKey=async()=>{const k=document.getElementById('dn-keyin').value.trim();if(!k)return;await fetch('/_admin/ai/config',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({api_key:k})});document.getElementById('dn-keyin').value='';dnKeyToggle();dnModels();};
  window.dnModels=async()=>{
    const s=document.getElementById('dn-mdl');
    try{const j=await(await fetch('/_admin/ai/models')).json(); s.innerHTML=(j.models||[]).map(m=>'<option value="'+m.id+'" '+(m.id===j.active_model?'selected':'')+'>'+m.display_name+'</option>').join('');}catch{}
  };
  window.dnFiles=fl=>{for(const f of fl){const r=new FileReader();if(f.type.startsWith('image/')||f.type==='application/pdf'){r.onload=()=>{ATTS.push({name:f.name,mime_type:f.type,data_base64:String(r.result).split(',')[1]||''});renderA();};r.readAsDataURL(f);}else{r.onload=()=>{ATTS.push({name:f.name,mime_type:'text/plain',text_content:String(r.result).slice(0,30000)});renderA();};r.readAsText(f);}}};
  function renderA(){document.getElementById('dn-atts').innerHTML=ATTS.map((a,i)=>'<span style="background:#1e3a8a;padding:2px 8px;border-radius:99px;">📎 '+a.name+'</span>').join('');}
  document.getElementById('dn-in').addEventListener('paste',e=>{for(const it of (e.clipboardData||{}).items||[]){if(it.kind==='file'){const f=it.getAsFile();if(f)dnFiles([f]);}}});
  function addM(c,h){const b=document.getElementById('dn-msgs'),d=document.createElement('div');d.className='dn-m '+c;d.innerHTML=h;b.appendChild(d);b.scrollTop=b.scrollHeight;return d;}
  window.dnSend=async()=>{
    const inp=document.getElementById('dn-in'), txt=inp.value.trim(); if(!txt&&!ATTS.length) return;
    const mdl=document.getElementById('dn-mdl').value, sa=ATTS.slice(); ATTS=[]; renderA(); inp.value='';
    addM('u',txt);
    const uid='u'+Date.now(), t0=Date.now();
    const box=addM('a','<div style="display:flex;justify-content:space-between;font-size:12px;color:#7dd3fc;"><span id="s'+uid+'"><span class="dn-dot"></span>Avvio...</span><span id="t'+uid+'">0.0s</span></div><div class="dn-bar"></div><div class="dn-log" id="l'+uid+'"></div><div class="dn-prev" id="p'+uid+'"></div>');
    const tm=setInterval(()=>{const el=document.getElementById('t'+uid);if(el)el.textContent=((Date.now()-t0)/1000).toFixed(1)+'s';},200);
    window._dnAb=new AbortController();
    document.getElementById('dn-sbtn').style.display='none'; document.getElementById('dn-xbtn').style.display='inline-block';
    try{
      const r=await fetch('/_admin/ai/propose-stream',{method:'POST',headers:{'Content-Type':'application/json'},signal:window._dnAb.signal,body:JSON.stringify({prompt:txt,target_name:CUR,model:mdl,attachments:sa})});
      const rd=r.body.getReader(), dec=new TextDecoder(); let buf='';
      while(true){
        const {value,done}=await rd.read(); if(done) break;
        buf+=dec.decode(value,{stream:true}); const parts=buf.split('\n\n'); buf=parts.pop()||'';
        for(const blk of parts){
          let ev='message',ds=''; for(const ln of blk.split('\n')){if(ln.startsWith('event:'))ev=ln.slice(6).trim();else if(ln.startsWith('data:'))ds+=ln.slice(5).trim();}
          if(!ds) continue; const p=JSON.parse(ds);
          if(ev==='status'){
            const sEl=document.getElementById('s'+uid); if(sEl) sEl.innerHTML='<span class="dn-dot"></span>'+p.detail;
            const lEl=document.getElementById('l'+uid); if(lEl&&p.stage!=='generating'){const dv=document.createElement('div');dv.textContent=p.detail;lEl.appendChild(dv);}
            const pEl=document.getElementById('p'+uid); if(pEl&&p.preview){pEl.style.display='block';pEl.textContent=p.preview;}
          }else if(ev==='error'){ clearInterval(tm); box.innerHTML='❌ '+p.error; }
          else if(ev==='result'){
            clearInterval(tm);
            box.innerHTML='<b>'+p.target_name+'</b> <span style="padding:2px 7px;border-radius:99px;font-size:11px;background:'+(p.sandbox_ok?'#065f46':'#7f1d1d')+'">'+(p.sandbox_ok?'VERIFY PASS':'WARN')+'</span><div style="margin:6px 0;">'+p.explanation+'</div><div style="font-size:11px;color:#94a3b8;">'+p.sandbox_detail+'</div>'+
              (p.proposed_source?'<div style="margin-top:8px;display:flex;gap:6px;"><button style="background:#059669;color:#fff;border:none;border-radius:6px;padding:6px 10px;font-weight:700;cursor:pointer;" onclick="dnDecide('+p.id+',\'approve\')">✅ Approva & Apri</button><button style="background:#991b1b;color:#fff;border:none;border-radius:6px;padding:6px 10px;font-weight:700;cursor:pointer;" onclick="dnDecide('+p.id+',\'reject\')">❌ Rifiuta</button></div>':'');
          }
        }
      }
    }catch(e){clearInterval(tm);box.innerHTML=e.name==='AbortError'?'⏹ Annullato':'❌ '+e;}
    finally{clearInterval(tm);document.getElementById('dn-sbtn').style.display='inline-block';document.getElementById('dn-xbtn').style.display='none';}
  };
  window.dnDecide=async(id,dec)=>{
    const r=await fetch('/_admin/ai/decide',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({id,decision:dec})});
    const j=await r.json();
    if(!r.ok){addM('a','❌ '+(j.error||''));return;}
    if(dec==='approve'){if(j.module_name&&j.module_name!==CUR)location.href='/app/'+encodeURIComponent(j.module_name);else location.reload();}
    else addM('a','❌ Rifiutata.');
  };
  dnModels();
})();
</script>`
