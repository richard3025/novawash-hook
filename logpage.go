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

// renderLogsHTML 渲染 /logs 的可视化仪表盘页面。
func (s *server) renderLogsHTML(w http.ResponseWriter, lines []string) {
	data, err := json.Marshal(lines)
	if err != nil {
		http.Error(w, "encode logs: "+err.Error(), http.StatusInternalServerError)
		return
	}
	page := strings.Replace(logPageHTML, "/*__LINES__*/", string(data), 1)
	page = strings.ReplaceAll(page, "{{VERSION}}", html.EscapeString(version))
	page = strings.ReplaceAll(page, "{{RING}}", strconv.Itoa(logRingSize))
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(page))
}

const logPageHTML = `<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<script>(function(){try{var t=localStorage.getItem('novawash-theme');if(t!=='light'&&t!=='dark'&&t!=='system'){t='system';}document.documentElement.dataset.theme=t;}catch(e){document.documentElement.dataset.theme='system';}})();</script>
<title>novawash-hook · 洗版通知中心</title>
<style>
:root{color-scheme:dark;--bg:#070b11;--panel:#101823;--panel2:#0b121b;--line:#1e2d3f;--fg:#e6eef7;--dim:#7f93a8;--accent:#58a6ff;--accent2:#a371f7;--green:#3fb950;--orange:#d29922;--red:#f85149;--cyan:#39c5cf;--panel-grad1:rgba(19,29,42,.92);--panel-grad2:rgba(12,19,28,.92);--sent-grad1:rgba(18,28,41,.95);--sent-grad2:rgba(11,18,27,.95);--btn-bg:#182636;--btn-bg-h:#1c3048;--cnt-bg:#1a2a3c;--input-bg:rgba(10,16,24,.9);--pill-bg:rgba(16,24,35,.8);--chip-bg:rgba(255,255,255,.03);--chip-border:rgba(255,255,255,.07);--chip-fg:#a9bdcf;--shadow:0 10px 30px rgba(0,0,0,.25);--glow1:rgba(88,166,255,.20);--glow2:rgba(163,113,247,.18);--glow3:rgba(57,197,207,.08)}
:root[data-theme="light"]{color-scheme:light;--bg:#f2f6fb;--panel:#ffffff;--panel2:#f7fafc;--line:#d7e0ea;--fg:#1a2634;--dim:#5e6f82;--accent:#1f6feb;--accent2:#8250df;--green:#1a7f37;--orange:#9a6700;--red:#cf222e;--cyan:#0e7c86;--panel-grad1:#ffffff;--panel-grad2:#f6f9fd;--sent-grad1:#ffffff;--sent-grad2:#f5f9fe;--btn-bg:#eef3fa;--btn-bg-h:#e3ecf7;--cnt-bg:#e7eef7;--input-bg:#ffffff;--pill-bg:#ffffff;--chip-bg:#f1f5fa;--chip-border:#dce4ee;--chip-fg:#41536a;--shadow:0 8px 24px rgba(34,58,92,.08);--glow1:rgba(88,166,255,.14);--glow2:rgba(163,113,247,.10);--glow3:rgba(57,197,207,.08)}
@media (prefers-color-scheme:light){:root[data-theme="system"]{color-scheme:light;--bg:#f2f6fb;--panel:#ffffff;--panel2:#f7fafc;--line:#d7e0ea;--fg:#1a2634;--dim:#5e6f82;--accent:#1f6feb;--accent2:#8250df;--green:#1a7f37;--orange:#9a6700;--red:#cf222e;--cyan:#0e7c86;--panel-grad1:#ffffff;--panel-grad2:#f6f9fd;--sent-grad1:#ffffff;--sent-grad2:#f5f9fe;--btn-bg:#eef3fa;--btn-bg-h:#e3ecf7;--cnt-bg:#e7eef7;--input-bg:#ffffff;--pill-bg:#ffffff;--chip-bg:#f1f5fa;--chip-border:#dce4ee;--chip-fg:#41536a;--shadow:0 8px 24px rgba(34,58,92,.08);--glow1:rgba(88,166,255,.14);--glow2:rgba(163,113,247,.10);--glow3:rgba(57,197,207,.08)}}
*{box-sizing:border-box}
html,body{margin:0;padding:0}
body{background:var(--bg);color:var(--fg);font:14px/1.55 -apple-system,BlinkMacSystemFont,"Segoe UI","PingFang SC","Hiragino Sans GB","Microsoft YaHei",sans-serif;min-height:100vh;overflow-x:hidden}
body::before{content:"";position:fixed;inset:-20% -10%;z-index:-1;pointer-events:none;background:
  radial-gradient(45% 45% at 12% 0%,var(--glow1),transparent 70%),
  radial-gradient(40% 40% at 95% 5%,var(--glow2),transparent 70%),
  radial-gradient(35% 35% at 50% 100%,var(--glow3),transparent 70%)}
.wrap{max-width:1280px;margin:0 auto;padding:26px 24px 44px}
.hero{display:flex;align-items:center;justify-content:space-between;gap:16px;flex-wrap:wrap}
.brand{display:flex;align-items:center;gap:14px}
.logo{width:48px;height:48px;border-radius:14px;display:flex;align-items:center;justify-content:center;font-size:24px;background:linear-gradient(135deg,rgba(88,166,255,.25),rgba(163,113,247,.25));border:1px solid rgba(88,166,255,.35);box-shadow:0 0 28px rgba(88,166,255,.18)}
h1{margin:0;font-size:22px;letter-spacing:.2px;font-weight:700}
.tagline{margin:3px 0 0;color:var(--dim);font-size:12.5px}
.hero-actions{display:flex;align-items:center;gap:8px;flex-wrap:wrap}
.pill{display:inline-flex;align-items:center;gap:6px;padding:5px 10px;border-radius:999px;border:1px solid var(--line);background:var(--pill-bg);font-size:12px;color:var(--dim);white-space:nowrap}
.pill.ok{color:var(--green);border-color:rgba(63,185,80,.35);background:rgba(63,185,80,.08)}
.pill.bad{color:var(--red);border-color:rgba(248,81,73,.35);background:rgba(248,81,73,.08)}
.pill.version{color:var(--accent);font-family:ui-monospace,Menlo,monospace}
.btn{display:inline-flex;align-items:center;gap:6px;background:var(--btn-bg);color:var(--fg);border:1px solid var(--line);border-radius:9px;padding:6px 11px;font:inherit;font-size:12.5px;cursor:pointer;transition:.15s;white-space:nowrap}
.btn:hover{border-color:var(--accent);background:var(--btn-bg-h)}
.btn.ghost{background:transparent}
.btn.spin{opacity:.55}
.theme-wrap{position:relative;display:inline-flex}
.theme-btn{width:34px;height:34px;padding:0;border-radius:50%;border:1px solid var(--line);background:var(--pill-bg);color:var(--accent);font:inherit;font-size:17px;line-height:1;display:inline-flex;align-items:center;justify-content:center;cursor:pointer;transition:.15s}
.theme-btn:hover{border-color:var(--accent);background:var(--btn-bg-h)}
.theme-btn:focus-visible{outline:2px solid var(--accent);outline-offset:2px}
.theme-menu{position:absolute;right:0;top:calc(100% + 8px);min-width:196px;display:flex;flex-direction:column;gap:2px;padding:5px;border:1px solid var(--line);border-radius:12px;background:var(--panel);box-shadow:var(--shadow);z-index:50}
.theme-menu[hidden]{display:none}
.theme-opt{display:flex;align-items:center;gap:8px;width:100%;padding:7px 9px;border:none;border-radius:8px;background:transparent;color:var(--dim);font:inherit;font-size:12.5px;text-align:left;cursor:pointer;white-space:nowrap;transition:.15s}
.theme-opt:hover{background:var(--btn-bg-h);color:var(--fg)}
.theme-opt.active{color:var(--fg);background:var(--btn-bg-h);font-weight:600}
.theme-opt:focus-visible{outline:2px solid var(--accent);outline-offset:-2px}
.theme-opt .check{margin-left:auto;color:var(--accent);opacity:0;font-size:12px}
.theme-opt.active .check{opacity:1}
.kpis{display:grid;grid-template-columns:repeat(4,minmax(0,1fr));gap:12px;margin:22px 0 18px}
.kpi{background:linear-gradient(180deg,var(--panel-grad1),var(--panel-grad2));border:1px solid var(--line);border-radius:15px;padding:14px 16px;display:flex;flex-direction:column;gap:2px;box-shadow:var(--shadow)}
.kpi-label{font-size:12px;color:var(--dim)}
.kpi-value{font-size:26px;font-weight:700;letter-spacing:.3px;font-variant-numeric:tabular-nums}
.kpi-hint{font-size:11.5px;color:var(--dim);min-height:17px}
.tabs{display:flex;align-items:center;gap:6px;border-bottom:1px solid var(--line);padding-bottom:0;flex-wrap:wrap}
.tab{background:transparent;color:var(--dim);border:none;border-bottom:2px solid transparent;padding:9px 12px;font:inherit;font-size:13.5px;cursor:pointer;display:inline-flex;align-items:center;gap:6px;transition:.15s}
.tab:hover{color:var(--fg)}
.tab.active{color:var(--fg);border-bottom-color:var(--accent)}
.cnt{display:inline-block;min-width:20px;padding:0 6px;border-radius:9px;background:var(--cnt-bg);color:var(--dim);font:11px/1.65 ui-monospace,Menlo,monospace}
.tab.active .cnt{color:var(--accent)}
.refresh-note{margin-left:auto;color:var(--dim);font-size:12px;padding:6px 0}
.toolbar{display:flex;align-items:center;gap:10px;flex-wrap:wrap;margin:14px 0 12px}
input[type=search]{flex:1;min-width:170px;max-width:420px;background:var(--input-bg);color:var(--fg);border:1px solid var(--line);border-radius:9px;padding:7px 10px;font:inherit;font-size:13px;outline:none}
input[type=search]:focus{border-color:var(--accent);box-shadow:0 0 0 3px rgba(88,166,255,.12)}
.chips{display:flex;gap:6px;flex-wrap:wrap}
.chip{cursor:pointer;border:1px solid var(--line);background:transparent;color:var(--dim);border-radius:999px;padding:4px 10px;font:inherit;font-size:12px;transition:.15s}
.chip:hover{color:var(--fg)}
.chip.active{color:#0b1624;background:linear-gradient(135deg,#7cc4ff,#a8c6ff);border-color:transparent;font-weight:600}
.empty{padding:48px 12px;text-align:center;color:var(--dim);font-size:13px}
.empty b{display:block;color:var(--fg);font-size:15px;margin-bottom:6px}
.sentlist{display:flex;flex-direction:column;gap:10px}
.sent-card{display:flex;gap:14px;background:linear-gradient(180deg,var(--sent-grad1),var(--sent-grad2));border:1px solid var(--line);border-left:3px solid var(--accent);border-radius:13px;padding:12px 14px;transition:.15s}
.sent-card:hover{border-color:rgba(88,166,255,.45);transform:translateY(-1px)}
.sent-card.type-movie{border-left-color:var(--accent2)}
.sent-card.type-series{border-left-color:var(--cyan)}
.sent-card.same{border-left-color:var(--orange)}
.sent-time{flex:0 0 56px;text-align:center;font-family:ui-monospace,Menlo,monospace;color:var(--dim);padding-top:2px}
.sent-time .sd{display:block;font-size:11px}
.sent-time .st{display:block;font-size:12px;color:var(--fg)}
.sent-body{min-width:0;flex:1}
.sent-head{display:flex;align-items:center;gap:7px;flex-wrap:wrap}
.sent-title{font-size:14px;font-weight:600;word-break:break-word}
.badge{font-size:10.5px;padding:2px 7px;border-radius:6px;border:1px solid var(--line);color:var(--dim);white-space:nowrap}
.type-badge{color:var(--accent);border-color:rgba(88,166,255,.3);background:rgba(88,166,255,.08)}
.type-movie .type-badge{color:var(--accent2);border-color:rgba(163,113,247,.35);background:rgba(163,113,247,.08)}
.same-badge{color:var(--orange);border-color:rgba(210,153,34,.35);background:rgba(210,153,34,.08)}
.count-badge{color:var(--dim)}
.sent-chips{display:flex;flex-wrap:wrap;gap:5px;margin-top:7px}
.chip-detail{font-size:11.5px;color:var(--chip-fg);background:var(--chip-bg);border:1px solid var(--chip-border);border-radius:6px;padding:2px 7px;white-space:nowrap}
.rawlist{display:flex;flex-direction:column;gap:2px;font-family:ui-monospace,SFMono-Regular,Menlo,monospace;font-size:12.5px}
.logline{display:flex;gap:10px;padding:4px 8px;border-radius:6px;white-space:pre-wrap;word-break:break-word}
.logline:hover{background:rgba(88,166,255,.07)}
.ts{color:var(--dim);flex:0 0 auto;white-space:nowrap;font-size:12px}
.msg{min-width:0}
.lvl-sent .msg{color:var(--green)}
.lvl-warn .msg{color:var(--orange)}
.lvl-error .msg{color:var(--red)}
.lvl-skip .msg{color:var(--dim)}
.lvl-scan .msg{color:var(--dim)}
.lvl-queued .msg{color:var(--accent)}
.scangroup{margin:4px 0;border-left:2px solid var(--line);padding-left:8px}
.scangroup>summary{cursor:pointer;color:var(--dim);font-size:12px;padding:3px 0;user-select:none}
.scangroup[open]>summary{color:var(--fg);margin-bottom:3px}
.rawcount{color:var(--dim);font-size:12px}
.foot{color:var(--dim);font-size:12px;margin-top:26px;border-top:1px solid var(--line);padding-top:12px}
@media(max-width:820px){.kpis{grid-template-columns:repeat(2,minmax(0,1fr))}.wrap{padding:18px 14px 30px}.sent-card{flex-direction:column;gap:6px}.sent-time{display:flex;gap:8px;text-align:left;flex:none}}
:root{--violet:#8b7cf6;--violet-2:#6d5df0;--sidebar-bg:rgba(8,13,22,.86);--sidebar-border:rgba(148,163,184,.13);--nav-active-bg:rgba(124,108,255,.16);--nav-active-fg:#d9d4ff;--banner-grad1:rgba(76,62,168,.42);--banner-grad2:rgba(13,23,38,.72);--module-bg:rgba(15,23,37,.74);--module-border:rgba(148,163,184,.13);--mini-bg:rgba(255,255,255,.028)}
:root[data-theme="light"]{--sidebar-bg:rgba(255,255,255,.92);--sidebar-border:#dce4ee;--nav-active-bg:rgba(109,93,240,.10);--nav-active-fg:#4736c9;--banner-grad1:rgba(109,93,240,.12);--banner-grad2:#f7f5ff;--module-bg:#ffffff;--module-border:#e2e8f2;--mini-bg:#f7f9fd}
@media (prefers-color-scheme:light){:root[data-theme="system"]{--sidebar-bg:rgba(255,255,255,.92);--sidebar-border:#dce4ee;--nav-active-bg:rgba(109,93,240,.10);--nav-active-fg:#4736c9;--banner-grad1:rgba(109,93,240,.12);--banner-grad2:#f7f5ff;--module-bg:#ffffff;--module-border:#e2e8f2;--mini-bg:#f7f9fd}}
.app{display:grid;grid-template-columns:248px minmax(0,1fr);min-height:100vh;max-width:1600px;margin:0 auto}
.sidebar{position:sticky;top:0;align-self:start;height:100vh;display:flex;flex-direction:column;gap:18px;padding:25px 18px 20px;border-right:1px solid var(--sidebar-border);background:var(--sidebar-bg);backdrop-filter:blur(18px);z-index:5}
.side-brand{display:flex;align-items:center;gap:12px;padding:0 6px}
.side-brand .logo{width:42px;height:42px;border-radius:13px;font-size:20px}
.side-brand h1{font-size:18px;margin:0;letter-spacing:0;white-space:nowrap}
.side-brand p{margin:2px 0 0;font-size:11.5px;color:var(--dim)}
.side-workspace{display:flex;gap:10px;align-items:center;padding:11px 12px;border:1px solid var(--sidebar-border);border-radius:15px;background:var(--module-bg)}
.ws-avatar{width:34px;height:34px;border-radius:11px;background:var(--nav-active-bg);display:flex;align-items:center;justify-content:center;font-size:16px;flex:0 0 auto}
.side-workspace strong{display:block;font-size:12.5px}
.side-workspace span{display:block;font-size:10.5px;color:var(--dim);margin-top:2px}
.side-nav{display:flex;flex-direction:column;gap:16px;flex:1}
.nav-group{display:flex;flex-direction:column;gap:4px}
.nav-label{font-size:10.5px;letter-spacing:.12em;color:var(--dim);padding:0 10px;margin-bottom:2px}
.nav-item{display:flex;align-items:center;gap:9px;width:100%;padding:9px 10px;border:1px solid transparent;border-radius:11px;background:transparent;color:var(--dim);font:inherit;font-size:13px;text-align:left;cursor:pointer;text-decoration:none;transition:.15s}
.nav-item:hover{color:var(--fg);background:var(--btn-bg)}
.nav-item.active{color:var(--nav-active-fg);background:var(--nav-active-bg);border-color:rgba(139,124,246,.2);font-weight:600}
.nav-count{margin-left:auto;font:11px/1.6 ui-monospace,Menlo,monospace;color:var(--dim);background:var(--cnt-bg);border-radius:8px;padding:0 6px;min-width:20px;text-align:center}
.nav-item.active .nav-count{color:var(--accent)}
.side-foot{margin-top:auto;padding:11px 8px 0;border-top:1px solid var(--sidebar-border);display:flex;align-items:center;gap:7px;color:var(--dim);font-size:11.5px}
.side-foot .dot,.banner .dot{width:7px;height:7px;border-radius:50%;background:var(--green);box-shadow:0 0 10px rgba(63,185,80,.65);display:inline-block;flex:0 0 auto}
.side-foot .side-version{margin-left:auto;color:var(--accent);font-family:ui-monospace,Menlo,monospace}
.main{min-width:0;padding:25px 28px 38px}
.topbar{display:flex;justify-content:space-between;align-items:flex-start;gap:16px;flex-wrap:wrap;margin-bottom:18px}
.topbar-title h1{font-size:23px;margin:2px 0 0;letter-spacing:.1px}
.eyebrow{font-size:10.5px;letter-spacing:.16em;color:var(--dim);font-weight:600}
.topbar-actions{display:flex;align-items:center;gap:8px;flex-wrap:wrap;justify-content:flex-end}
.refresh-note{color:var(--dim);font-size:11.5px;padding:5px 10px;border:1px solid var(--line);border-radius:999px;background:var(--pill-bg);margin-left:0;white-space:nowrap}
.banner{position:relative;overflow:hidden;display:flex;align-items:center;justify-content:space-between;gap:20px;border:1px solid rgba(139,124,246,.22);border-radius:20px;background:linear-gradient(110deg,var(--banner-grad1),var(--banner-grad2));padding:22px 24px;margin:0 0 24px;box-shadow:var(--shadow)}
.banner-eyebrow{display:flex;align-items:center;gap:7px;font-size:11.5px;color:var(--dim);margin-bottom:6px}
.banner h2{margin:0 0 5px;font-size:22px;letter-spacing:.2px}
.banner p{margin:0;color:var(--dim);font-size:12.5px}
.banner-art{font-size:78px;opacity:.13;line-height:1;transform:rotate(-8deg);user-select:none}
.section-head{display:flex;align-items:baseline;justify-content:space-between;gap:12px;margin:0 0 12px}
.section-head h2{font-size:16px;margin:0}
.section-sub{color:var(--dim);font-size:11.5px}
.overview{display:grid;grid-template-columns:repeat(3,minmax(0,1fr));gap:12px;margin-bottom:22px}
.module-card{background:linear-gradient(180deg,var(--module-bg),var(--panel2));border:1px solid var(--module-border);border-radius:16px;padding:14px 15px 13px;box-shadow:var(--shadow)}
.module-head{display:flex;align-items:center;gap:8px;margin-bottom:11px;font-size:13px;font-weight:600}
.module-ico{width:26px;height:26px;border-radius:8px;display:inline-flex;align-items:center;justify-content:center;background:var(--nav-active-bg);font-size:14px}
.mini-grid{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:8px}
.mini-stat{background:var(--mini-bg);border:1px solid var(--module-border);border-radius:11px;padding:9px 10px;display:flex;flex-direction:column;gap:2px;min-width:0}
.mini-label{font-size:11px;color:var(--dim)}
.mini-value{font-size:20px;font-weight:700;letter-spacing:.2px;font-variant-numeric:tabular-nums;line-height:1.25}
.mini-value.small{font-size:16px}
.mini-hint{font-size:10.5px;color:var(--dim);min-height:14px;line-height:1.3;word-break:break-word}
.content-grid{display:grid;grid-template-columns:minmax(0,1.75fr) minmax(260px,.8fr);gap:16px;align-items:start}
.panel{background:linear-gradient(180deg,var(--panel-grad1),var(--panel-grad2));border:1px solid var(--line);border-radius:17px;padding:16px 17px;box-shadow:var(--shadow)}
.panel-head{display:flex;align-items:baseline;justify-content:space-between;gap:10px}
.panel-head h2{font-size:15px;margin:0}
.panel-sub{font-size:11px;color:var(--dim)}
.side-panels{display:flex;flex-direction:column;gap:16px;min-width:0}
.activity-panel{min-height:160px}
.activity-list{display:flex;flex-direction:column;margin-top:8px}
.activity-empty{color:var(--dim);font-size:12px;padding:22px 0 8px;text-align:center}
.activity-item{display:flex;gap:9px;align-items:flex-start;padding:10px 0;border-bottom:1px solid var(--line)}
.activity-item:last-child{border-bottom:none;padding-bottom:2px}
.activity-time{flex:0 0 78px;font:10.5px/1.5 ui-monospace,Menlo,monospace;color:var(--dim);white-space:nowrap;padding-top:2px}
.activity-body{min-width:0;flex:1}
.activity-top{display:flex;align-items:center;gap:6px;flex-wrap:wrap;margin-bottom:3px}
.activity-badge{font-size:10px;padding:1px 6px;border-radius:5px;border:1px solid var(--line);color:var(--dim);white-space:nowrap}
.activity-msg{font-size:12px;color:var(--fg);overflow:hidden;text-overflow:ellipsis;display:-webkit-box;-webkit-line-clamp:2;-webkit-box-orient:vertical;line-height:1.45;word-break:break-word}
.act-sent{color:var(--green);border-color:rgba(63,185,80,.35);background:rgba(63,185,80,.08)}
.act-scan{color:var(--accent);border-color:rgba(88,166,255,.3);background:rgba(88,166,255,.08)}
.act-warn{color:var(--orange);border-color:rgba(210,153,34,.35);background:rgba(210,153,34,.08)}
.act-error{color:var(--red);border-color:rgba(248,81,73,.35);background:rgba(248,81,73,.08)}
.act-queued{color:var(--accent2);border-color:rgba(163,113,247,.35);background:rgba(163,113,247,.08)}
.act-cd2{color:#c7b8ff;border-color:rgba(139,124,246,.38);background:rgba(139,124,246,.1)}
.act-baseline{color:var(--cyan);border-color:rgba(57,197,207,.35);background:rgba(57,197,207,.08)}
.info-list{display:flex;flex-direction:column;margin-top:6px}
.info-row{display:flex;justify-content:space-between;gap:12px;font-size:12px;padding:9px 0;border-bottom:1px solid var(--line)}
.info-row:last-child{border-bottom:none}
.info-row span{color:var(--dim)}
.info-row strong{font-weight:600;color:var(--fg)}
.lvl-cd2 .msg{color:var(--accent2)}
.lvl-baseline .msg{color:var(--cyan)}
.lvl-queued .msg{color:var(--accent)}
@media(max-width:1100px){.overview{grid-template-columns:repeat(2,minmax(0,1fr))}.content-grid{grid-template-columns:1fr}.side-panels{display:grid;grid-template-columns:repeat(2,minmax(0,1fr))}}
@media(max-width:860px){.app{grid-template-columns:minmax(0,1fr)}.sidebar{position:static;height:auto;border-right:none;border-bottom:1px solid var(--sidebar-border);padding:14px 16px;display:block;backdrop-filter:none;min-width:0}.side-brand{margin-bottom:10px}.side-brand .logo{width:36px;height:36px;font-size:18px}.side-brand h1{font-size:17px}.side-workspace,.nav-label,.side-foot{display:none}.side-nav{flex-direction:row;align-items:center;gap:6px;overflow-x:auto}.nav-group{flex-direction:row;gap:4px}.nav-item{width:auto;white-space:nowrap;padding:7px 10px}.nav-count{margin-left:0}.main{padding:18px 14px 30px}.topbar{margin-bottom:12px}.banner{padding:18px;margin-bottom:18px}.banner-art{font-size:48px}.banner p{max-width:90%}}
@media(max-width:640px){.overview{grid-template-columns:1fr}.side-panels{grid-template-columns:1fr}.mini-grid{grid-template-columns:repeat(2,minmax(0,1fr))}.topbar-actions{width:100%;justify-content:flex-start}.refresh-note{order:5}.theme-menu{left:0;right:auto}.panel{padding:14px}.activity-time{flex-basis:68px}}
</style>
</head>
<body>
<div class="app">
  <aside class="sidebar">
    <div class="side-brand">
      <div class="logo">🔄</div>
      <div>
        <h1>novawash-hook</h1>
        <p>NovaEmby → Telegram</p>
      </div>
    </div>
    <div class="side-workspace">
      <div class="ws-avatar">🔄</div>
      <div>
        <strong>洗版通知工作台</strong>
        <span>本地实例 · 后台服务</span>
      </div>
    </div>
    <nav class="side-nav" aria-label="主导航">
      <div class="nav-group">
        <div class="nav-label">工作台</div>
        <button class="nav-item active" data-tab="sent" type="button">🔄 洗版记录 <span class="nav-count" id="c-sent">0</span></button>
        <button class="nav-item" data-tab="raw" type="button">📜 原始日志 <span class="nav-count" id="c-raw">0</span></button>
      </div>
      <div class="nav-group">
        <div class="nav-label">系统</div>
        <a class="nav-item" href="#activity-panel">🕒 最近活动</a>
        <a class="nav-item" href="/healthz" target="_blank" rel="noopener">🩺 健康检查</a>
      </div>
    </nav>
    <div class="side-foot"><span class="dot"></span><span>本地实例</span><span class="side-version">{{VERSION}}</span></div>
  </aside>

  <main class="main">
    <header class="topbar">
      <div class="topbar-title">
        <div class="eyebrow">NOVAEMBY → TELEGRAM</div>
        <h1>洗版通知中心</h1>
      </div>
      <div class="topbar-actions">
        <span class="pill" id="health-pill">● 检查中</span>
        <span class="refresh-note" id="refresh-note">自动刷新 · 每 5 秒</span>
        <div class="theme-wrap" id="theme-wrap">
          <button class="theme-btn" id="theme-btn" type="button" aria-haspopup="menu" aria-expanded="false" aria-label="主题" title="主题">☀️</button>
          <div class="theme-menu" id="theme-menu" role="menu" aria-labelledby="theme-btn" hidden>
            <button class="theme-opt" type="button" role="menuitemradio" aria-checked="false" data-theme-opt="system">🖥️ 自动（跟随系统）<span class="check">✓</span></button>
            <button class="theme-opt" type="button" role="menuitemradio" aria-checked="false" data-theme-opt="light">☀️ 浅色<span class="check">✓</span></button>
            <button class="theme-opt" type="button" role="menuitemradio" aria-checked="false" data-theme-opt="dark">🌙 深色<span class="check">✓</span></button>
          </div>
        </div>
        <button class="btn ghost" id="btn-refresh" type="button">↻ 刷新</button>
        <button class="btn" id="btn-pause" type="button">⏸ 暂停刷新</button>
      </div>
    </header>

    <section class="banner">
      <div>
        <div class="banner-eyebrow"><span class="dot"></span> 本地服务运行中</div>
        <h2>洗版通知工作台</h2>
        <p>实时汇总 NovaEmby 的洗版记录、原始日志和运行状态</p>
      </div>
      <div class="banner-art" aria-hidden="true">🔄</div>
    </section>

    <div class="section-head"><h2>运行概况</h2><span class="section-sub">实时数据</span></div>
    <section class="overview" aria-label="运行概况">
      <div class="module-card">
        <div class="module-head"><span class="module-ico">📨</span>洗版通知</div>
        <div class="mini-grid">
          <div class="mini-stat"><span class="mini-label">已发送洗版</span><strong class="mini-value" id="kpi-sent">0</strong><span class="mini-hint">内存日志内</span></div>
          <div class="mini-stat"><span class="mini-label">今日发送</span><strong class="mini-value" id="kpi-today">0</strong><span class="mini-hint" id="kpi-today-date"></span></div>
        </div>
      </div>
      <div class="module-card">
        <div class="module-head"><span class="module-ico">🩺</span>质量与日志</div>
        <div class="mini-grid">
          <div class="mini-stat"><span class="mini-label">警告 / 错误</span><strong class="mini-value" id="kpi-issues">0</strong><span class="mini-hint">warn + error 行</span></div>
          <div class="mini-stat"><span class="mini-label">内存日志</span><strong class="mini-value" id="kpi-lines">0</strong><span class="mini-hint">最近 {{RING}} 行</span></div>
        </div>
      </div>
      <div class="module-card">
        <div class="module-head"><span class="module-ico">📊</span>运行状态</div>
        <div class="mini-grid">
          <div class="mini-stat"><span class="mini-label">运行内存</span><strong class="mini-value" id="kpi-mem">—</strong><span class="mini-hint" id="kpi-uptime">…</span></div>
          <div class="mini-stat"><span class="mini-label">最近扫描</span><strong class="mini-value small" id="kpi-lastscan">—</strong><span class="mini-hint">日志内最近一次</span></div>
        </div>
      </div>
    </section>

    <div class="content-grid">
      <section id="panel-sent" class="panel">
        <div class="panel-head"><h2>🔄 洗版记录</h2><span class="panel-sub">从内存日志解析的发送记录</span></div>
        <div class="toolbar">
          <input type="search" id="search-sent" placeholder="搜索：剧名 / S01E05 / 时间">
          <div class="chips" id="sent-filters">
            <button class="chip active" data-filter="all">全部</button>
            <button class="chip" data-filter="series">剧集</button>
            <button class="chip" data-filter="movie">电影</button>
            <button class="chip" data-filter="same">同名覆盖</button>
          </div>
        </div>
        <div id="sent-list" class="sentlist"></div>
      </section>

      <section id="panel-raw" class="panel" hidden>
        <div class="panel-head"><h2>📜 原始日志</h2><span class="panel-sub">内存环形缓冲</span></div>
        <div class="toolbar">
          <input type="search" id="search-raw" placeholder="搜索日志…">
          <div class="chips" id="raw-filters">
            <button class="chip active" data-filter="all">全部</button>
            <button class="chip" data-filter="sent">已发送</button>
            <button class="chip" data-filter="warn">警告</button>
            <button class="chip" data-filter="error">错误</button>
            <button class="chip" data-filter="skip">跳过</button>
            <button class="chip" data-filter="scan">扫描</button>
            <button class="chip" data-filter="cd2">CD2</button>
            <button class="chip" data-filter="baseline">基线</button>
          </div>
          <span class="rawcount" id="raw-count"></span>
        </div>
        <div id="raw-list" class="rawlist"></div>
      </section>

      <aside class="side-panels">
        <section class="panel activity-panel" id="activity-panel">
          <div class="panel-head"><h2>🕒 最近活动</h2><span class="panel-sub">最新动态</span></div>
          <div id="activity-list" class="activity-list"></div>
        </section>
        <section class="panel info-panel">
          <div class="panel-head"><h2>服务信息</h2><span class="panel-sub">当前实例</span></div>
          <div class="info-list">
            <div class="info-row"><span>版本</span><strong>{{VERSION}}</strong></div>
            <div class="info-row"><span>日志缓冲</span><strong>{{RING}} 行</strong></div>
            <div class="info-row"><span>自动刷新</span><strong id="info-auto">每 5 秒</strong></div>
            <div class="info-row"><span>主题</span><strong id="info-theme">自动（跟随系统）</strong></div>
          </div>
        </section>
      </aside>
    </div>

    <footer class="foot">日志来自内存环形缓冲（最近 {{RING}} 行）· 更早的记录见服务器上的 novawash-hook.log / .log.1</footer>
  </main>
</div>
<script>
const LINES = /*__LINES__*/;
let parsed = [];
let tab = 'sent';
let sentFilter = 'all';
let rawFilter = 'all';
let sentQ = '';
let rawQ = '';
let auto = true;
let busy = false;

function el(tag, cls, text) {
  const e = document.createElement(tag);
  if (cls) e.className = cls;
  if (text !== undefined && text !== null) e.textContent = text;
  return e;
}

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
  else if (tag === 'cd2') level = 'cd2';
  else if (tag === 'baseline') level = 'baseline';
  else if (tag === 'queued') level = 'queued';
  return {ts: ts, msg: msg, level: level, tag: tag};
}

function parseAll(lines) { parsed = lines.map(classify); }

function parseSent(p) {
  let s = p.msg.replace(/^\[[^\]]+\]\s*/, '');
  let same = false;
  const prefix = '(同名覆盖) ';
  if (s.indexOf(prefix) === 0) { same = true; s = s.slice(prefix.length); }
  let count = 0;
  const m = s.match(/^共\s*(\d+)\s*条，首条:\s*([\s\S]*)$/);
  if (m) { count = parseInt(m[1], 10); s = m[2]; }
  const parts = s.split(' / ');
  const title = parts.shift() || '';
  let type = 'other';
  if (title.indexOf('剧集') >= 0) type = 'series';
  else if (title.indexOf('电影') >= 0) type = 'movie';
  return {title: title, parts: parts, same: same, count: count, type: type};
}

function makeSentCard(p, s) {
  const card = el('article', 'sent-card type-' + s.type + (s.same ? ' same' : ''));
  const tm = p.ts.match(/^(\d{4})\/(\d{2})\/(\d{2}) (\d{2}:\d{2}:\d{2})$/);
  const time = el('div', 'sent-time');
  if (tm) {
    time.appendChild(el('span', 'sd', tm[2] + '/' + tm[3]));
    time.appendChild(el('span', 'st', tm[4]));
  } else {
    time.textContent = p.ts;
  }
  card.appendChild(time);

  const body = el('div', 'sent-body');
  const head = el('div', 'sent-head');
  const typeName = s.type === 'series' ? '剧集' : (s.type === 'movie' ? '电影' : '其他');
  head.appendChild(el('span', 'badge type-badge', typeName));
  head.appendChild(el('span', 'sent-title', s.title));
  if (s.same) head.appendChild(el('span', 'badge same-badge', '同名覆盖'));
  if (s.count > 1) head.appendChild(el('span', 'badge count-badge', '共 ' + s.count + ' 条'));
  body.appendChild(head);

  if (s.parts.length) {
    const chips = el('div', 'sent-chips');
    for (let i = 0; i < s.parts.length; i++) {
      if (!s.parts[i]) continue;
      chips.appendChild(el('span', 'chip-detail', s.parts[i]));
    }
    body.appendChild(chips);
  }
  card.appendChild(body);
  return card;
}

function matches(p, q) {
  if (!q) return true;
  return p.msg.toLowerCase().indexOf(q) >= 0 || p.ts.indexOf(q) >= 0;
}

function emptyBox(box, title, sub) {
  const e = el('div', 'empty');
  e.appendChild(el('b', '', title));
  if (sub) e.appendChild(document.createTextNode(sub));
  box.appendChild(e);
}

function renderSent() {
  const box = document.getElementById('sent-list');
  box.textContent = '';
  let list = parsed.filter(function (p) { return p.level === 'sent'; });
  list = list.map(function (p) { return {p: p, s: parseSent(p)}; });
  if (sentFilter === 'series') list = list.filter(function (x) { return x.s.type === 'series'; });
  else if (sentFilter === 'movie') list = list.filter(function (x) { return x.s.type === 'movie'; });
  else if (sentFilter === 'same') list = list.filter(function (x) { return x.s.same; });
  if (sentQ) list = list.filter(function (x) { return matches(x.p, sentQ); });

  if (!list.length) {
    if (parsed.some(function (p) { return p.level === 'sent'; })) emptyBox(box, '没有匹配的洗版记录', '换个关键词或筛选试试');
    else emptyBox(box, '还没有洗版记录', '内存日志里没有 [sent] 行；可切到「原始日志」查看全部');
    return;
  }
  for (let i = 0; i < list.length; i++) box.appendChild(makeSentCard(list[i].p, list[i].s));
}

function renderRaw() {
  const box = document.getElementById('raw-list');
  box.textContent = '';
  let list = parsed;
  if (rawFilter !== 'all') list = list.filter(function (p) { return p.level === rawFilter; });
  if (rawQ) list = list.filter(function (p) { return matches(p, rawQ); });
  document.getElementById('raw-count').textContent = list.length + ' 行';
  if (!list.length) { emptyBox(box, '没有匹配的日志', ''); return; }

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
      if (list[i].ts && list[j - 1].ts) range = ' · ' + list[i].ts.slice(11) + '–' + list[j - 1].ts.slice(11);
      s.textContent = '扫描日志 × ' + (j - i) + range;
      d.appendChild(s);
      for (let k = i; k < j; k++) d.appendChild(makeLogRow(list[k]));
      box.appendChild(d);
      i = j;
    } else {
      box.appendChild(makeLogRow(p));
      i++;
    }
  }
}

function makeLogRow(p) {
  const row = el('div', 'logline lvl-' + p.level);
  row.appendChild(el('span', 'ts', p.ts));
  row.appendChild(el('span', 'msg', p.msg));
  return row;
}

function activityMeta(p) {
  if (p.level === 'sent') return {label: '已发送', cls: 'act-sent'};
  if (p.level === 'scan') return {label: '扫描', cls: 'act-scan'};
  if (p.level === 'warn') return {label: '警告', cls: 'act-warn'};
  if (p.level === 'error') return {label: '错误', cls: 'act-error'};
  if (p.level === 'queued') return {label: '排队', cls: 'act-queued'};
  if (p.level === 'cd2') return {label: 'CD2', cls: 'act-cd2'};
  if (p.level === 'baseline') return {label: '基线', cls: 'act-baseline'};
  if (p.level === 'skip') return {label: '跳过', cls: ''};
  return {label: '动态', cls: ''};
}

function renderActivity() {
  const box = document.getElementById('activity-list');
  if (!box) return;
  box.textContent = '';
  let list = parsed.filter(function (p) {
    if (p.level === 'sent' || p.level === 'warn' || p.level === 'error' ||
        p.level === 'queued' || p.level === 'cd2' || p.level === 'baseline' || p.level === 'skip') return true;
    return p.level === 'scan' && p.msg.indexOf('扫描完成') >= 0;
  });
  list = list.slice(-8).reverse();
  if (!list.length) {
    box.appendChild(el('div', 'activity-empty', '暂无动态'));
    return;
  }
  for (let i = 0; i < list.length; i++) {
    const p = list[i];
    const meta = activityMeta(p);
    const item = el('div', 'activity-item');
    item.appendChild(el('span', 'activity-time', p.ts ? p.ts.slice(5, 16) : ''));
    const body = el('div', 'activity-body');
    const top = el('div', 'activity-top');
    top.appendChild(el('span', 'activity-badge ' + meta.cls, meta.label));
    body.appendChild(top);
    body.appendChild(el('div', 'activity-msg', p.msg.replace(/^\[[^\]]+\]\s*/, '')));
    item.appendChild(body);
    box.appendChild(item);
  }
}

function render() {
  const sent = parsed.filter(function (p) { return p.level === 'sent'; });
  const warns = parsed.filter(function (p) { return p.level === 'warn'; });
  const errs = parsed.filter(function (p) { return p.level === 'error'; });
  document.getElementById('c-sent').textContent = String(sent.length);
  document.getElementById('c-raw').textContent = String(parsed.length);
  document.getElementById('kpi-sent').textContent = String(sent.length);
  document.getElementById('kpi-issues').textContent = String(warns.length + errs.length);

  const now = new Date();
  const pad = function (n) { return n < 10 ? '0' + n : '' + n; };
  const todayStr = now.getFullYear() + '/' + pad(now.getMonth() + 1) + '/' + pad(now.getDate());
  document.getElementById('kpi-today').textContent = String(sent.filter(function (p) { return p.ts.indexOf(todayStr) === 0; }).length);
  document.getElementById('kpi-today-date').textContent = todayStr;

  document.getElementById('kpi-lines').textContent = String(parsed.length);
  let lastScan = '';
  for (let i = parsed.length - 1; i >= 0; i--) {
    if (parsed[i].level === 'scan') { lastScan = parsed[i].ts ? parsed[i].ts.slice(5, 16) : ''; break; }
  }
  document.getElementById('kpi-lastscan').textContent = lastScan || '—';

  renderSent();
  renderRaw();
  renderActivity();
}

function switchTab(t) {
  tab = t;
  document.querySelectorAll('.nav-item[data-tab]').forEach(function (b) {
    b.classList.toggle('active', b.getAttribute('data-tab') === t);
  });
  document.getElementById('panel-sent').hidden = (t !== 'sent');
  document.getElementById('panel-raw').hidden = (t !== 'raw');
}

function setAutoState() {
  document.getElementById('refresh-note').textContent = auto ? '自动刷新 · 每 5 秒' : '已暂停自动刷新';
  document.getElementById('btn-pause').textContent = auto ? '⏸ 暂停刷新' : '▶ 继续刷新';
  const infoAuto = document.getElementById('info-auto');
  if (infoAuto) infoAuto.textContent = auto ? '每 5 秒' : '已暂停';
}

function fmtUptime(sec) {
  if (sec === undefined || sec === null) return '';
  sec = Math.floor(sec);
  const d = Math.floor(sec / 86400);
  const h = Math.floor((sec % 86400) / 3600);
  const m = Math.floor((sec % 3600) / 60);
  if (d > 0) return d + ' 天 ' + h + ' 小时';
  if (h > 0) return h + ' 小时 ' + m + ' 分';
  return m + ' 分';
}

async function refreshHealth() {
  try {
    const r = await fetch('/healthz', {cache: 'no-store'});
    if (!r.ok) throw new Error('HTTP ' + r.status);
    const d = await r.json();
    const pill = document.getElementById('health-pill');
    if (d.ok) {
      pill.textContent = '● 运行正常';
      pill.classList.add('ok');
      document.getElementById('kpi-mem').textContent = (Number(d.heap_mb) || 0).toFixed(1) + ' MB';
      let hint = '协程 ' + (d.goroutines || '?');
      if (d.uptime_sec !== undefined) hint += ' · 已运行 ' + fmtUptime(d.uptime_sec);
      document.getElementById('kpi-uptime').textContent = hint;
    } else {
      pill.textContent = '● 异常';
      pill.classList.add('bad');
    }
  } catch (e) {
    const pill = document.getElementById('health-pill');
    pill.textContent = '● 离线';
    pill.classList.add('bad');
  }
}

async function load() {
  if (busy) return;
  busy = true;
  document.getElementById('btn-refresh').classList.add('spin');
  try {
    const u = new URL(location.href);
    u.searchParams.set('format', 'json');
    const r = await fetch(u.toString(), {cache: 'no-store'});
    if (!r.ok) throw new Error('HTTP ' + r.status);
    const d = await r.json();
    if (Array.isArray(d.lines)) { parseAll(d.lines); render(); }
    await refreshHealth();
  } catch (e) {
    document.getElementById('refresh-note').textContent = '刷新失败: ' + e.message;
    return;
  } finally {
    busy = false;
    document.getElementById('btn-refresh').classList.remove('spin');
  }
  setAutoState();
}

document.querySelectorAll('.nav-item[data-tab]').forEach(function (b) {
  b.addEventListener('click', function () { switchTab(b.getAttribute('data-tab')); });
});
document.getElementById('search-sent').addEventListener('input', function (e) { sentQ = e.target.value.trim().toLowerCase(); renderSent(); });
document.getElementById('search-raw').addEventListener('input', function (e) { rawQ = e.target.value.trim().toLowerCase(); renderRaw(); });
document.getElementById('sent-filters').addEventListener('click', function (e) {
  const b = e.target.closest('.chip'); if (!b) return;
  sentFilter = b.getAttribute('data-filter');
  this.querySelectorAll('.chip').forEach(function (c) { c.classList.toggle('active', c === b); });
  renderSent();
});
document.getElementById('raw-filters').addEventListener('click', function (e) {
  const b = e.target.closest('.chip'); if (!b) return;
  rawFilter = b.getAttribute('data-filter');
  this.querySelectorAll('.chip').forEach(function (c) { c.classList.toggle('active', c === b); });
  renderRaw();
});
document.getElementById('btn-pause').addEventListener('click', function () { auto = !auto; setAutoState(); });
document.getElementById('btn-refresh').addEventListener('click', function () { load(); });
setInterval(function () { if (auto) load(); }, 5000);
setInterval(refreshHealth, 30000);

const THEME_KEY = 'novawash-theme';
const THEME_LABELS = { system: '自动（跟随系统）', light: '浅色', dark: '深色' };
const themeWrap = document.getElementById('theme-wrap');
const themeBtn = document.getElementById('theme-btn');
const themeMenu = document.getElementById('theme-menu');
const darkQuery = window.matchMedia ? window.matchMedia('(prefers-color-scheme: dark)') : null;
function currentTheme() {
  const t = document.documentElement.dataset.theme;
  return (t === 'light' || t === 'dark') ? t : 'system';
}
function syncThemeUI() {
  const cur = currentTheme();
  document.querySelectorAll('.theme-opt').forEach(function (b) {
    const on = b.getAttribute('data-theme-opt') === cur;
    b.classList.toggle('active', on);
    b.setAttribute('aria-checked', on ? 'true' : 'false');
  });
  // 圆形按钮显示当前实际生效的主题：自动模式跟随系统深浅
  let effective = cur;
  if (cur === 'system' && darkQuery) effective = darkQuery.matches ? 'dark' : 'light';
  themeBtn.textContent = effective === 'dark' ? '🌙' : '☀️';
  themeBtn.title = '主题：' + THEME_LABELS[cur];
  themeBtn.setAttribute('aria-label', '主题：' + THEME_LABELS[cur]);
  const infoTheme = document.getElementById('info-theme');
  if (infoTheme) infoTheme.textContent = THEME_LABELS[cur];
}
function setThemeMenu(open) {
  themeMenu.hidden = !open;
  themeBtn.setAttribute('aria-expanded', open ? 'true' : 'false');
}
themeBtn.addEventListener('click', function (e) {
  e.stopPropagation();
  setThemeMenu(themeMenu.hidden);
  if (!themeMenu.hidden) {
    const active = themeMenu.querySelector('.theme-opt.active');
    if (active) active.focus({ preventScroll: true });
  }
});
themeMenu.addEventListener('click', function (e) {
  const b = e.target.closest('.theme-opt');
  if (!b) return;
  const t = b.getAttribute('data-theme-opt');
  document.documentElement.dataset.theme = t;
  try { localStorage.setItem(THEME_KEY, t); } catch (e) {}
  syncThemeUI();
  setThemeMenu(false);
  themeBtn.focus({ preventScroll: true });
});
document.addEventListener('click', function (e) {
  if (!themeMenu.hidden && !themeWrap.contains(e.target)) setThemeMenu(false);
});
document.addEventListener('keydown', function (e) {
  if (e.key === 'Escape' && !themeMenu.hidden) {
    setThemeMenu(false);
    themeBtn.focus();
  }
});
if (darkQuery) {
  const onSystemChange = function () { syncThemeUI(); };
  if (darkQuery.addEventListener) darkQuery.addEventListener('change', onSystemChange);
  else if (darkQuery.addListener) darkQuery.addListener(onSystemChange);
}
syncThemeUI();

parseAll(LINES);
render();
setAutoState();
refreshHealth();
</script>
</body>
</html>`
