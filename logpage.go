package main

import (
	"encoding/json"
	"html"
	"net/http"
	"strconv"
	"strings"
)

// logRingSize 是内存里保留的日志行数（/logs 页面读这个环形缓冲）。
const logRingSize = 2000

// renderLogsHTML 渲染 /logs 的可视化页面：
// 默认只看「洗版记录」（[sent] 行），可切「原始日志」；级别上色、扫描日志折叠；
// 前端定时用 ?format=json 拉取新日志（可暂停 / 手动刷新）。
func (s *server) renderLogsHTML(w http.ResponseWriter, lines []string) {
	data, err := json.Marshal(lines)
	if err != nil {
		http.Error(w, "encode logs: "+err.Error(), http.StatusInternalServerError)
		return
	}
	page := strings.Replace(logPageHTML, "/*__LINES__*/", string(data), 1)
	page = strings.Replace(page, "{{VERSION}}", html.EscapeString(version), 1)
	page = strings.Replace(page, "{{RING}}", strconv.Itoa(logRingSize), 1)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(page))
}

const logPageHTML = `<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>novawash-hook · 洗版记录</title>
<style>
:root{color-scheme:dark;--bg:#0b0f14;--panel:#121820;--border:#223041;--fg:#dbe6f1;--dim:#7d8fa3;--accent:#58a6ff;--green:#3fb950;--orange:#d29922;--red:#f85149}
*{box-sizing:border-box}
body{margin:0;background:var(--bg);color:var(--fg);font:14px/1.55 -apple-system,BlinkMacSystemFont,"Segoe UI","PingFang SC","Hiragino Sans GB","Microsoft YaHei",sans-serif}
.top{display:flex;align-items:center;justify-content:space-between;gap:16px;padding:18px 22px 12px;flex-wrap:wrap}
h1{margin:0;font-size:19px;letter-spacing:.2px}
.sub{color:var(--dim);font-size:12px;margin-top:2px}
.ver{color:var(--accent);font-family:ui-monospace,Menlo,monospace}
.stats{color:var(--dim);font-size:12px;display:flex;gap:14px;flex-wrap:wrap}
.stats b{color:var(--fg);font-weight:600}
.toolbar{display:flex;align-items:center;gap:10px;padding:10px 22px;border-top:1px solid var(--border);border-bottom:1px solid var(--border);background:var(--panel);flex-wrap:wrap;position:sticky;top:0;z-index:2}
.tabs{display:flex;gap:6px}
.tab{background:transparent;color:var(--dim);border:1px solid transparent;border-radius:7px;padding:5px 10px;font:inherit;cursor:pointer}
.tab:hover{color:var(--fg)}
.tab.active{color:var(--fg);background:#1b2735;border-color:#2b4057}
.cnt{display:inline-block;min-width:18px;padding:0 5px;border-radius:9px;background:#1b2735;color:var(--dim);font:11px/1.6 ui-monospace,Menlo,monospace;margin-left:3px}
.tab.active .cnt{color:var(--accent)}
#search{flex:1;min-width:160px;background:#0c1219;color:var(--fg);border:1px solid var(--border);border-radius:7px;padding:6px 9px;font:inherit;outline:none}
#search:focus{border-color:var(--accent)}
.actions{display:flex;align-items:center;gap:8px}
.state{color:var(--dim);font-size:12px;white-space:nowrap}
.btn{background:#1b2735;color:var(--fg);border:1px solid var(--border);border-radius:7px;padding:5px 10px;font:inherit;cursor:pointer;white-space:nowrap}
.btn:hover{border-color:var(--accent)}
main{padding:14px 22px 30px;max-width:1500px}
.logline{display:flex;gap:12px;padding:4px 8px;border-radius:6px;font:12.5px/1.65 ui-monospace,SFMono-Regular,Menlo,monospace;white-space:pre-wrap;word-break:break-word}
.logline:hover{background:rgba(88,166,255,.07)}
.ts{color:var(--dim);flex:0 0 auto;white-space:nowrap}
.msg{min-width:0}
.lvl-sent .msg{color:var(--green)}
.lvl-warn .msg{color:var(--orange)}
.lvl-error .msg{color:var(--red)}
.lvl-skip .msg{color:var(--dim)}
.lvl-scan .msg{color:#5c6d7e}
.lvl-queued .msg{color:var(--accent)}
.sentlist .logline{background:var(--panel);border:1px solid var(--border);margin-bottom:6px;padding:8px 10px}
.empty{padding:42px 8px;color:var(--dim);text-align:center;font-size:13px}
.scangroup{margin:4px 0;border-left:2px solid var(--border);padding-left:8px}
.scangroup>summary{cursor:pointer;color:var(--dim);font-size:12px;padding:3px 0;user-select:none}
.scangroup[open]>summary{color:var(--fg);margin-bottom:3px}
.foot{color:var(--dim);font-size:12px;padding:0 22px 24px}
</style>
</head>
<body>
<header class="top">
  <div>
    <h1>novawash-hook</h1>
    <div class="sub">洗版通知日志 · <span class="ver">{{VERSION}}</span></div>
  </div>
  <div class="stats" id="stats"></div>
</header>
<div class="toolbar">
  <div class="tabs">
    <button class="tab active" id="tab-sent">洗版记录<span class="cnt" id="c-sent">0</span></button>
    <button class="tab" id="tab-raw">原始日志<span class="cnt" id="c-raw">0</span></button>
  </div>
  <input id="search" type="search" placeholder="搜索：剧名 / S01E05 / 时间">
  <div class="actions">
    <span class="state" id="refresh-state">自动刷新 5s</span>
    <button class="btn" id="btn-pause">暂停</button>
    <button class="btn" id="btn-refresh">立即刷新</button>
  </div>
</div>
<main id="view"></main>
<div class="foot">日志来自内存环形缓冲（最近 {{RING}} 行）；更早的记录见服务器上的 novawash-hook.log / .log.1</div>
<script>
const LINES = /*__LINES__*/;
let parsed = [];
let tab = 'sent';
let q = '';
let auto = true;

function classify(line) {
  const m = line.match(/^(\d{4}\/\d{2}\/\d{2} \d{2}:\d{2}:\d{2})\s([\s\S]*)$/);
  let ts = '', msg = line;
  if (m) { ts = m[1]; msg = m[2]; }
  let tag = '';
  const tm = msg.match(/^\[([^\]]+)\]/);
  if (tm) tag = tm[1].toLowerCase();
  let level = 'default';
  if (tag.indexOf('sent') === 0) level = 'sent';
  else if (tag === 'warn' || tag === 'deny') level = 'warn';
  else if (tag === 'error') level = 'error';
  else if (tag === 'skip') level = 'skip';
  else if (tag === 'scan') level = 'scan';
  else if (tag === 'queued') level = 'queued';
  return {ts: ts, msg: msg, level: level, tag: tag};
}

function parseAll(lines) { parsed = lines.map(classify); }

function makeLine(p) {
  const row = document.createElement('div');
  row.className = 'logline lvl-' + p.level;
  const t = document.createElement('span');
  t.className = 'ts'; t.textContent = p.ts;
  const m = document.createElement('span');
  m.className = 'msg'; m.textContent = p.msg;
  row.appendChild(t); row.appendChild(m);
  return row;
}

function matches(p) {
  if (!q) return true;
  return p.msg.toLowerCase().indexOf(q) >= 0 || p.ts.indexOf(q) >= 0;
}

function emptyMsg(view, text) {
  const d = document.createElement('div');
  d.className = 'empty'; d.textContent = text;
  view.appendChild(d);
}

function renderRaw(view, list) {
  let i = 0;
  while (i < list.length) {
    const p = list[i];
    if (p.level === 'scan') {
      let j = i;
      while (j < list.length && list[j].level === 'scan') j++;
      const d = document.createElement('details');
      d.className = 'scangroup';
      const s = document.createElement('summary');
      let range = '';
      if (list[i].ts && list[j-1].ts) range = ' · ' + list[i].ts.slice(11) + '–' + list[j-1].ts.slice(11);
      s.textContent = '扫描日志 × ' + (j - i) + range;
      d.appendChild(s);
      for (let k = i; k < j; k++) d.appendChild(makeLine(list[k]));
      view.appendChild(d);
      i = j;
    } else {
      view.appendChild(makeLine(p));
      i++;
    }
  }
}

function render() {
  const view = document.getElementById('view');
  view.textContent = '';
  const all = parsed.filter(matches);
  const sent = all.filter(function (p) { return p.level === 'sent'; });

  const totalSent = parsed.filter(function (p) { return p.level === 'sent'; }).length;
  const totalWarn = parsed.filter(function (p) { return p.level === 'warn'; }).length;
  const totalErr = parsed.filter(function (p) { return p.level === 'error'; }).length;
  document.getElementById('c-sent').textContent = String(totalSent);
  document.getElementById('c-raw').textContent = String(parsed.length);
  document.getElementById('stats').textContent = '日志 ' + parsed.length + ' 行 · 已发送 ' + totalSent + ' · 警告 ' + totalWarn + ' · 错误 ' + totalErr;

  if (tab === 'sent') {
    view.className = 'sentlist';
    if (!sent.length) {
      emptyMsg(view, q ? '没有匹配的洗版记录' : '还没有洗版记录（内存日志里没有 [sent] 行）。可切到「原始日志」查看全部。');
      return;
    }
    for (let i = 0; i < sent.length; i++) view.appendChild(makeLine(sent[i]));
  } else {
    view.className = '';
    if (!all.length) { emptyMsg(view, q ? '没有匹配的日志' : '暂无日志'); return; }
    renderRaw(view, all);
  }
}

function setAutoState() {
  document.getElementById('refresh-state').textContent = auto ? '自动刷新 5s' : '已暂停';
  document.getElementById('btn-pause').textContent = auto ? '暂停' : '继续';
}

let busy = false;
async function load() {
  if (busy) return;
  busy = true;
  try {
    const u = new URL(location.href);
    u.searchParams.set('format', 'json');
    const r = await fetch(u.toString(), {cache: 'no-store'});
    if (!r.ok) throw new Error('HTTP ' + r.status);
    const d = await r.json();
    if (Array.isArray(d.lines)) { parseAll(d.lines); render(); }
  } catch (e) {
    document.getElementById('refresh-state').textContent = '刷新失败: ' + e.message;
    return;
  } finally {
    busy = false;
  }
  setAutoState();
}

document.getElementById('tab-sent').addEventListener('click', function () {
  tab = 'sent'; this.classList.add('active'); document.getElementById('tab-raw').classList.remove('active'); render();
});
document.getElementById('tab-raw').addEventListener('click', function () {
  tab = 'raw'; this.classList.add('active'); document.getElementById('tab-sent').classList.remove('active'); render();
});
document.getElementById('search').addEventListener('input', function (e) {
  q = e.target.value.trim().toLowerCase(); render();
});
document.getElementById('btn-pause').addEventListener('click', function () { auto = !auto; setAutoState(); });
document.getElementById('btn-refresh').addEventListener('click', function () { load(); });
setInterval(function () { if (auto) load(); }, 5000);

parseAll(LINES);
render();
setAutoState();
</script>
</body>
</html>`
