import React, { useState, useRef, useMemo } from "react";
import {
  Search, ArrowRight, X, Plus, CalendarDays, List,
  ChevronLeft, ExternalLink, Image as ImageIcon, Link2, Trash2, BookOpen,
} from "lucide-react";

// ── design tokens ────────────────────────────────────────────────
const C = {
  paper: "#F3F1EA", panel: "#FBFAF6", ink: "#1C1B17", soft: "#6B6A61",
  faint: "#9C9A8E", line: "#E2DED3", hair: "#D8D4C7",
  green: "#1F7A46", greenDeep: "#155C34", greenTint: "#E5EFE6",
  gold: "#DFA328", red: "#B23B2E", redTint: "#F4E3DF",
};
const MONO = "'JetBrains Mono', ui-monospace, monospace";
const SANS = "'Space Grotesk', system-ui, sans-serif";

// ── sample library with metadata ─────────────────────────────────
const SEED = [
  {
    name: "Shakshuka", min: 25, tag: "veg",
    grad: "linear-gradient(140deg,#E8552F,#C0361B 55%,#7A1F12)",
    source: "https://cooking.example.com/shakshuka",
    ingredients: ["2 tbsp olive oil", "1 onion, sliced", "1 red pepper", "2 garlic cloves", "400g chopped tomatoes", "1 tsp cumin", "4 eggs", "Feta + parsley to finish"],
    method: "Soften onion & pepper in oil, 8 min.\nAdd garlic + cumin, stir 1 min.\nPour in tomatoes, simmer 10 min till thick.\nMake wells, crack in eggs, cover, cook 5–6 min.\nScatter feta and parsley.",
  },
  {
    name: "Miso Ramen", min: 30, tag: "soup",
    grad: "linear-gradient(140deg,#C98A3B,#7A4A1E 70%,#3A2410)",
    source: "https://cooking.example.com/miso-ramen",
    ingredients: ["3 tbsp white miso", "1L chicken stock", "2 nests ramen noodles", "2 soft-boiled eggs", "Corn, spring onion, nori"],
    method: "Whisk miso into hot stock, don't boil.\nCook noodles separately.\nAssemble bowls, top with egg, corn, nori.",
  },
  {
    name: "Carbonara", min: 20, tag: "fast",
    grad: "linear-gradient(140deg,#EFE6CE,#CDBB94 60%,#8A7A52)",
    source: "", ingredients: ["200g spaghetti", "100g guanciale", "2 eggs + 1 yolk", "50g pecorino", "Lots of black pepper"],
    method: "",
  },
  { name: "Chicken Katsu Curry", min: 45, tag: "prep", ingredients: [], method: "", source: "" },
  { name: "Beef Chili", min: 60, tag: "one-pot", ingredients: [], method: "", source: "" },
  { name: "Margherita Pizza", min: 40, tag: "bake", ingredients: [], method: "", source: "" },
  { name: "Pad Thai", min: 25, tag: "wok", ingredients: [], method: "", source: "" },
  { name: "Roast Chicken", min: 90, tag: "sunday", ingredients: [], method: "", source: "" },
  { name: "Lentil Dahl", min: 35, tag: "veg", ingredients: [], method: "", source: "" },
  { name: "Fish Tacos", min: 30, tag: "fast", ingredients: [], method: "", source: "" },
  { name: "Greek Salad", min: 15, tag: "veg", ingredients: [], method: "", source: "" },
  { name: "Bibimbap", min: 40, tag: "bowl", ingredients: [], method: "", source: "" },
  { name: "Butter Chicken", min: 50, tag: "prep", ingredients: [], method: "", source: "" },
  { name: "Pesto Gnocchi", min: 18, tag: "fast", ingredients: [], method: "", source: "" },
  { name: "Shepherd's Pie", min: 70, tag: "bake", ingredients: [], method: "", source: "" },
  { name: "Tom Yum Soup", min: 35, tag: "soup", ingredients: [], method: "", source: "" },
].map((r, i) => ({ id: "r" + i, img: "", ...r }));

const DOW = ["SUN", "MON", "TUE", "WED", "THU", "FRI", "SAT"];
function useWeek() {
  return useMemo(() => {
    const base = new Date();
    return Array.from({ length: 7 }, (_, i) => {
      const d = new Date(base); d.setDate(base.getDate() + i);
      return { key: d.toISOString().slice(0, 10), dow: DOW[d.getDay()], date: d.getDate(), isToday: i === 0 };
    });
  }, []);
}

// ── swipeable + tappable row ─────────────────────────────────────
function Row({ children, dir, onCommit, onTap, threshold = 92, bg }) {
  const [dx, setDx] = useState(0);
  const [dragging, setDragging] = useState(false);
  const [flash, setFlash] = useState(false);
  const sx = useRef(0), sy = useRef(0), moved = useRef(0), cancelled = useRef(false);
  const TAP_SLOP = 8; // px of movement in ANY direction still counts as a tap

  const down = (e) => {
    if (e.target.closest("button")) return;
    sx.current = e.clientX; sy.current = e.clientY;
    moved.current = 0; cancelled.current = false; setDragging(true);
    e.currentTarget.setPointerCapture(e.pointerId);
  };
  const move = (e) => {
    if (!dragging) return;
    const ax = e.clientX - sx.current, ay = e.clientY - sy.current;
    moved.current = Math.max(moved.current, Math.hypot(ax, ay));
    // vertical intent → this is a scroll, never a swipe
    if (Math.abs(ay) > Math.abs(ax) && Math.abs(ay) > TAP_SLOP) { setDx(0); return; }
    const d = dir === "right" ? Math.max(0, ax) : Math.min(0, ax);
    setDx(Math.max(-160, Math.min(160, d)));
  };
  const finish = (isTap) => {
    if (!dragging) return; setDragging(false);
    if (Math.abs(dx) >= threshold) {
      setDx(dir === "right" ? 380 : -380);
      setTimeout(() => { onCommit(); setDx(0); }, 130);
    } else {
      setDx(0);
      if (isTap && moved.current < TAP_SLOP && onTap) {
        onTap();
        if (dir === "right") { setFlash(true); setTimeout(() => setFlash(false), 320); }
      }
    }
  };
  const up = () => finish(!cancelled.current);
  const cancel = () => { cancelled.current = true; finish(false); }; // scroll cancels the gesture
  const progress = Math.min(1, Math.abs(dx) / threshold);

  return (
    <div style={{ position: "relative", overflow: "hidden" }}>
      <div style={{
        position: "absolute", inset: 0, display: "flex", alignItems: "center",
        justifyContent: dir === "right" ? "flex-start" : "flex-end", padding: "0 20px",
        background: bg, opacity: progress, color: dir === "right" ? C.greenDeep : C.red,
        fontFamily: MONO, fontSize: 12, letterSpacing: ".08em", fontWeight: 600,
      }}>
        {dir === "right" ? <>STAGE <ArrowRight size={14} style={{ marginLeft: 6 }} /></>
          : <><X size={14} style={{ marginRight: 6 }} /> REMOVE</>}
      </div>
      <div onPointerDown={down} onPointerMove={move} onPointerUp={up} onPointerCancel={cancel}
        style={{
          transform: `translateX(${dx}px)`,
          transition: dragging ? "none" : "transform .18s cubic-bezier(.2,.8,.2,1)",
          background: C.panel, position: "relative", touchAction: "pan-y", cursor: "pointer", userSelect: "none",
        }}>
        {flash && <div style={{ position: "absolute", inset: 0, background: C.greenTint, pointerEvents: "none", animation: "flash .32s ease-out" }} />}
        {children}
      </div>
    </div>
  );
}

const Bullet = ({ filled }) => (
  <span style={{
    width: 9, height: 9, borderRadius: "50%", flexShrink: 0,
    border: `1.5px solid ${filled ? C.green : C.faint}`,
    background: filled ? C.green : "transparent",
    boxShadow: filled ? `0 0 0 3px ${C.greenTint}` : "none",
  }} />
);

const Thumb = ({ r, size = 28 }) => {
  if (r.img) return <img src={r.img} alt="" style={{ width: size, height: size, borderRadius: 7, objectFit: "cover", flexShrink: 0 }} />;
  if (r.grad) return <span style={{ width: size, height: size, borderRadius: 7, background: r.grad, flexShrink: 0 }} />;
  return null;
};

// ── recipe detail sheet ──────────────────────────────────────────
function Detail({ r, week, onClose, onStage, update }) {
  const [urlOpen, setUrlOpen] = useState(false);
  const [urlVal, setUrlVal] = useState("");
  const set = (patch) => update(r.id, patch);
  const setIng = (i, v) => { const a = [...r.ingredients]; a[i] = v; set({ ingredients: a }); };
  const delIng = (i) => set({ ingredients: r.ingredients.filter((_, x) => x !== i) });
  const addIng = () => set({ ingredients: [...r.ingredients, ""] });

  return (
    <div style={{
      position: "absolute", inset: 0, background: C.paper, zIndex: 40,
      display: "flex", flexDirection: "column", animation: "slideUp .22s cubic-bezier(.2,.8,.2,1)",
    }}>
      {/* top bar */}
      <div style={{
        display: "flex", alignItems: "center", justifyContent: "space-between",
        padding: "12px 14px", borderBottom: `1px solid ${C.line}`, background: C.paper, flexShrink: 0,
      }}>
        <button onClick={onClose} style={{ display: "flex", alignItems: "center", gap: 3, border: "none",
          background: "none", cursor: "pointer", color: C.soft, fontFamily: SANS, fontSize: 15 }}>
          <ChevronLeft size={20} /> Recipes
        </button>
        <button onClick={() => { onStage(r); onClose(); }} style={{ display: "flex", alignItems: "center", gap: 6,
          background: C.green, color: C.paper, border: "none", borderRadius: 8, padding: "7px 13px",
          fontFamily: MONO, fontSize: 12, fontWeight: 600, letterSpacing: ".06em", cursor: "pointer" }}>
          STAGE <ArrowRight size={14} />
        </button>
      </div>

      <div style={{ overflowY: "auto", flex: 1 }}>
        {/* hero image */}
        {r.img || r.grad ? (
          <div style={{ position: "relative", height: 190, background: r.grad, overflow: "hidden" }}>
            {r.img && <img src={r.img} alt="" style={{ width: "100%", height: "100%", objectFit: "cover" }} />}
            <button onClick={() => { setUrlOpen(true); }} style={{ position: "absolute", right: 12, bottom: 12,
              background: "rgba(28,27,23,.72)", color: C.paper, border: "none", borderRadius: 7, padding: "6px 10px",
              fontFamily: MONO, fontSize: 11, cursor: "pointer", display: "flex", alignItems: "center", gap: 5 }}>
              <ImageIcon size={13} /> replace
            </button>
          </div>
        ) : (
          <button onClick={() => setUrlOpen(true)} style={{ width: "100%", height: 150, border: `1.5px dashed ${C.hair}`,
            background: C.panel, cursor: "pointer", display: "flex", flexDirection: "column", alignItems: "center",
            justifyContent: "center", gap: 8, color: C.faint, fontFamily: SANS, fontSize: 14 }}>
            <ImageIcon size={26} /> Add a photo
          </button>
        )}
        {urlOpen && (
          <div style={{ display: "flex", gap: 8, padding: "10px 16px", background: C.panel, borderBottom: `1px solid ${C.line}` }}>
            <input autoFocus value={urlVal} onChange={(e) => setUrlVal(e.target.value)}
              placeholder="Paste image URL…" style={{ flex: 1, border: `1px solid ${C.hair}`, borderRadius: 8,
                padding: "8px 10px", fontFamily: SANS, fontSize: 14, background: C.paper }} />
            <button onClick={() => { set({ img: urlVal, grad: urlVal ? "" : r.grad }); setUrlOpen(false); setUrlVal(""); }}
              style={{ border: "none", background: C.ink, color: C.paper, borderRadius: 8, padding: "0 14px",
                fontFamily: MONO, fontSize: 12, cursor: "pointer" }}>Set</button>
          </div>
        )}

        <div style={{ padding: "16px 20px 40px" }}>
          {/* title + meta */}
          <input value={r.name} onChange={(e) => set({ name: e.target.value })}
            style={{ border: "none", background: "none", fontFamily: SANS, fontSize: 24, fontWeight: 700,
              letterSpacing: "-.02em", color: C.ink, width: "100%", padding: 0 }} />
          <div style={{ display: "flex", alignItems: "center", gap: 8, marginTop: 4, marginBottom: 14 }}>
            <span style={{ fontFamily: MONO, fontSize: 11, color: C.soft, letterSpacing: ".06em" }}>{r.min}m</span>
            <span style={{ width: 3, height: 3, borderRadius: "50%", background: C.faint }} />
            <span style={{ fontFamily: MONO, fontSize: 11, color: C.soft }}>{r.tag}</span>
          </div>

          {/* source link */}
          <div style={{ marginBottom: 22 }}>
            {r.source ? (
              <div style={{ display: "flex", gap: 8, alignItems: "center" }}>
                <a href={r.source} target="_blank" rel="noreferrer" style={{ flex: 1, display: "flex", alignItems: "center",
                  gap: 8, textDecoration: "none", background: C.greenTint, color: C.greenDeep, borderRadius: 9,
                  padding: "11px 13px", fontFamily: SANS, fontSize: 14, fontWeight: 500 }}>
                  <ExternalLink size={16} /> Open instructions
                  <span style={{ marginLeft: "auto", fontFamily: MONO, fontSize: 10, opacity: .7,
                    whiteSpace: "nowrap", overflow: "hidden", textOverflow: "ellipsis", maxWidth: 130 }}>
                    {r.source.replace(/^https?:\/\//, "")}
                  </span>
                </a>
                <button onClick={() => set({ source: "" })} style={{ border: `1px solid ${C.hair}`, background: "none",
                  color: C.faint, borderRadius: 8, padding: 9, cursor: "pointer", display: "flex" }}><X size={15} /></button>
              </div>
            ) : (
              <div style={{ display: "flex", alignItems: "center", gap: 8, border: `1px solid ${C.hair}`,
                borderRadius: 9, padding: "10px 12px", background: C.panel }}>
                <Link2 size={16} color={C.faint} />
                <input value={r.source} onChange={(e) => set({ source: e.target.value })}
                  placeholder="Paste recipe website link…" style={{ flex: 1, border: "none", background: "none",
                    fontFamily: SANS, fontSize: 14, color: C.ink }} />
              </div>
            )}
          </div>

          {/* ingredients — loose list */}
          <SectionLabel>INGREDIENTS</SectionLabel>
          <div style={{ marginBottom: 22 }}>
            {r.ingredients.length === 0 && (
              <div style={{ color: C.faint, fontSize: 14, padding: "2px 0 8px" }}>Nothing yet — add lines freely.</div>
            )}
            {r.ingredients.map((ing, i) => (
              <div key={i} style={{ display: "flex", alignItems: "center", gap: 10, padding: "3px 0" }}>
                <span style={{ width: 5, height: 5, borderRadius: "50%", background: C.faint, flexShrink: 0 }} />
                <input value={ing} onChange={(e) => setIng(i, e.target.value)} placeholder="ingredient…"
                  style={{ flex: 1, border: "none", background: "none", fontFamily: SANS, fontSize: 15, color: C.ink, padding: "2px 0" }} />
                <button onClick={() => delIng(i)} style={{ border: "none", background: "none", color: C.faint,
                  cursor: "pointer", display: "flex", opacity: .6 }}><Trash2 size={14} /></button>
              </div>
            ))}
            <button onClick={addIng} style={{ display: "flex", alignItems: "center", gap: 7, border: "none",
              background: "none", cursor: "pointer", color: C.green, fontFamily: SANS, fontSize: 14, padding: "8px 0 0" }}>
              <Plus size={16} /> add ingredient
            </button>
          </div>

          {/* method — free-form */}
          <SectionLabel>METHOD</SectionLabel>
          <textarea value={r.method} onChange={(e) => set({ method: e.target.value })}
            placeholder="Free-form notes — one step per line, or paste from anywhere…"
            style={{ width: "100%", minHeight: 130, resize: "vertical", border: `1px solid ${C.hair}`,
              borderRadius: 10, background: C.panel, padding: "12px 13px", fontFamily: SANS, fontSize: 15,
              lineHeight: 1.55, color: C.ink, marginTop: 4 }} />
        </div>
      </div>
    </div>
  );
}
const SectionLabel = ({ children }) => (
  <div style={{ fontFamily: MONO, fontSize: 11, fontWeight: 600, letterSpacing: ".12em", color: C.faint, marginBottom: 8 }}>{children}</div>
);

// ── app ──────────────────────────────────────────────────────────
export default function App() {
  const week = useWeek();
  const [lib, setLib] = useState(SEED);
  const [staged, setStaged] = useState([]);
  const [q, setQ] = useState("");
  const [view, setView] = useState("plan");
  const [picker, setPicker] = useState(null);
  const [openId, setOpenId] = useState(null);
  const eid = useRef(0);

  const filtered = useMemo(() => {
    const s = q.trim().toLowerCase();
    return s ? lib.filter((r) => (r.name + " " + r.tag).toLowerCase().includes(s)) : lib;
  }, [lib, q]);

  const recById = (id) => lib.find((r) => r.id === id);
  const stageCount = (id) => staged.filter((s) => s.recipeId === id).length;
  const unassigned = staged.filter((s) => !s.day).length;
  const dayOf = (k) => week.find((d) => d.key === k);

  const stage = (r) => setStaged((p) => [...p, { eid: "e" + eid.current++, recipeId: r.id, day: null }]);
  const remove = (id) => setStaged((p) => p.filter((s) => s.eid !== id));
  const assign = (id, day) => { setStaged((p) => p.map((s) => (s.eid === id ? { ...s, day } : s))); setPicker(null); };
  const update = (id, patch) => setLib((p) => p.map((r) => (r.id === id ? { ...r, ...patch } : r)));
  const addNew = () => {
    const name = q.trim(); if (!name) return;
    const r = { id: "r" + Date.now(), name, min: 30, tag: "new", img: "", grad: "", source: "", ingredients: [], method: "" };
    setLib((p) => [r, ...p]); setQ(""); setOpenId(r.id);
  };

  const openRecipe = openId ? recById(openId) : null;

  return (
    <div style={{ minHeight: "100vh", background: C.paper, fontFamily: SANS, color: C.ink }}>
      <style>{`
        @import url('https://fonts.googleapis.com/css2?family=Space+Grotesk:wght@400;500;600;700&family=JetBrains+Mono:wght@400;500;600&display=swap');
        *{box-sizing:border-box}
        ::-webkit-scrollbar{width:8px;height:8px}
        ::-webkit-scrollbar-thumb{background:${C.hair};border-radius:8px}
        input:focus,textarea:focus{outline:none}
        button:focus-visible,a:focus-visible{outline:2px solid ${C.green};outline-offset:2px}
        textarea::placeholder,input::placeholder{color:${C.faint}}
        @keyframes slideUp{from{transform:translateY(14px);opacity:0}to{transform:translateY(0);opacity:1}}
        @keyframes flash{from{opacity:.55}to{opacity:0}}
        @media (prefers-reduced-motion:reduce){*{animation:none!important;transition:none!important}}
      `}</style>

      <div style={{ maxWidth: 440, margin: "0 auto", minHeight: "100vh", position: "relative", background: C.paper,
        borderLeft: `1px solid ${C.line}`, borderRight: `1px solid ${C.line}`, overflow: "hidden" }}>

        {/* header */}
        <header style={{ padding: "18px 20px 14px", borderBottom: `1px solid ${C.line}`, background: C.paper, position: "sticky", top: 0, zIndex: 20 }}>
          <div style={{ display: "flex", alignItems: "baseline", justifyContent: "space-between" }}>
            <div style={{ display: "flex", alignItems: "baseline", gap: 8 }}>
              <span style={{ fontSize: 22, fontWeight: 700, letterSpacing: "-.02em" }}>mise</span>
              <span style={{ fontFamily: MONO, fontSize: 10, color: C.faint, letterSpacing: ".14em" }}>
                {week[0].dow} {week[0].date} — {week[6].dow} {week[6].date}
              </span>
            </div>
            <div style={{ display: "flex", border: `1px solid ${C.hair}`, borderRadius: 8, overflow: "hidden" }}>
              {[["plan", List], ["week", CalendarDays]].map(([v, Icon]) => (
                <button key={v} onClick={() => setView(v)} aria-label={v} style={{ padding: "6px 9px", border: "none",
                  cursor: "pointer", background: view === v ? C.ink : "transparent", color: view === v ? C.paper : C.soft, display: "flex" }}>
                  <Icon size={15} />
                </button>
              ))}
            </div>
          </div>
        </header>

        {view === "plan" ? (
          <>
            {/* staging area */}
            <section style={{ background: C.panel, borderBottom: `2px solid ${C.hair}` }}>
              <div style={{ display: "flex", alignItems: "center", justifyContent: "space-between", padding: "12px 20px 8px" }}>
                <span style={{ fontFamily: MONO, fontSize: 11, fontWeight: 600, letterSpacing: ".12em", color: C.greenDeep }}>STAGED · NEXT 7 DAYS</span>
                <span style={{ fontFamily: MONO, fontSize: 11, color: C.soft }}>
                  {staged.length} meal{staged.length !== 1 ? "s" : ""}
                  {unassigned > 0 && <span style={{ color: C.gold }}> · {unassigned} to set</span>}
                </span>
              </div>
              <div style={{ maxHeight: 216, overflowY: "auto" }}>
                {staged.length === 0 ? (
                  <div style={{ padding: "18px 20px 24px", color: C.faint, fontSize: 14, lineHeight: 1.5 }}>Swipe a recipe right to plan it for the week.</div>
                ) : staged.map((s) => {
                  const r = recById(s.recipeId); if (!r) return null;
                  const d = s.day && dayOf(s.day);
                  return (
                    <div key={s.eid}>
                      <Row dir="left" bg={C.redTint} onCommit={() => remove(s.eid)} onTap={() => setPicker(picker === s.eid ? null : s.eid)}>
                        <div style={{ display: "flex", alignItems: "center", gap: 10, padding: "9px 14px 9px 20px", borderBottom: `1px solid ${C.line}` }}>
                          <Bullet filled />
                          {(r.img || r.grad) && <Thumb r={r} size={26} />}
                          <span style={{ flex: 1, fontSize: 15, fontWeight: 500 }}>{r.name}</span>
                          <button onClick={() => setPicker(picker === s.eid ? null : s.eid)} style={{ fontFamily: MONO, fontSize: 11,
                            fontWeight: 600, letterSpacing: ".06em", padding: "4px 9px", borderRadius: 6, cursor: "pointer",
                            border: `1px solid ${d ? C.green : C.hair}`, background: d ? C.greenTint : "transparent",
                            color: d ? C.greenDeep : C.faint, display: "flex", alignItems: "center", gap: 5 }}>
                            {d ? <>{d.dow} {d.date}</> : "SET DAY"}
                            {d?.isToday && <span style={{ width: 5, height: 5, borderRadius: "50%", background: C.gold }} />}
                          </button>
                          <button onClick={() => setOpenId(r.id)} aria-label="open recipe" style={{ border: "none", background: "none", cursor: "pointer", color: C.faint, display: "flex" }}><BookOpen size={16} /></button>
                          <button onClick={() => remove(s.eid)} aria-label="remove" style={{ border: "none", background: "none", cursor: "pointer", color: C.faint, display: "flex" }}><X size={16} /></button>
                        </div>
                      </Row>
                      {picker === s.eid && (
                        <div style={{ display: "flex", gap: 5, padding: "8px 20px 12px", background: C.panel, borderBottom: `1px solid ${C.line}`, flexWrap: "wrap" }}>
                          {week.map((w) => (
                            <button key={w.key} onClick={() => assign(s.eid, w.key)} style={{ fontFamily: MONO, fontSize: 11,
                              fontWeight: 600, cursor: "pointer", padding: "6px 8px", borderRadius: 6, minWidth: 46,
                              border: `1px solid ${s.day === w.key ? C.green : C.hair}`, background: s.day === w.key ? C.green : C.paper,
                              color: s.day === w.key ? C.paper : C.ink, textAlign: "center", lineHeight: 1.3 }}>
                              <div>{w.dow}</div><div style={{ fontSize: 13 }}>{w.date}</div>
                            </button>
                          ))}
                        </div>
                      )}
                    </div>
                  );
                })}
              </div>
            </section>

            {/* search */}
            <div style={{ position: "sticky", top: 64, zIndex: 10, background: C.paper, padding: "12px 20px", borderBottom: `1px solid ${C.line}` }}>
              <div style={{ display: "flex", alignItems: "center", gap: 9, background: C.panel, border: `1px solid ${C.hair}`, borderRadius: 10, padding: "9px 12px" }}>
                <Search size={16} color={C.faint} />
                <input value={q} onChange={(e) => setQ(e.target.value)} onKeyDown={(e) => { if (e.key === "Enter" && filtered.length === 0) addNew(); }}
                  placeholder="Filter recipes…" style={{ border: "none", background: "none", flex: 1, fontFamily: SANS, fontSize: 15, color: C.ink }} />
                {q && <button onClick={() => setQ("")} style={{ border: "none", background: "none", cursor: "pointer", color: C.faint, display: "flex" }}><X size={15} /></button>}
              </div>
            </div>

            {/* library */}
            <section style={{ paddingBottom: 40 }}>
              {filtered.length === 0 ? (
                <button onClick={addNew} style={{ width: "100%", textAlign: "left", border: "none", background: "none",
                  cursor: "pointer", padding: "16px 20px", display: "flex", alignItems: "center", gap: 10, color: C.green, fontFamily: SANS, fontSize: 15 }}>
                  <Plus size={17} /> Add “{q}” as a new recipe
                </button>
              ) : filtered.map((r) => {
                const n = stageCount(r.id);
                return (
                  <Row key={r.id} dir="right" bg={C.greenTint} onCommit={() => stage(r)} onTap={() => stage(r)}>
                    <div style={{ display: "flex", alignItems: "center", gap: 11, padding: "10px 16px 10px 20px", borderBottom: `1px solid ${C.line}` }}>
                      <Bullet filled={n > 0} />
                      {(r.img || r.grad) && <Thumb r={r} />}
                      <span style={{ flex: 1, fontSize: 15, fontWeight: 500 }}>{r.name}</span>
                      {r.source && <Link2 size={13} color={C.faint} />}
                      {n > 0 && <span style={{ fontFamily: MONO, fontSize: 11, fontWeight: 600, color: C.greenDeep, background: C.greenTint, padding: "2px 7px", borderRadius: 6 }}>×{n}</span>}
                      <span style={{ fontFamily: MONO, fontSize: 10, color: C.faint, letterSpacing: ".06em" }}>{r.min}m</span>
                      <button onClick={() => setOpenId(r.id)} aria-label="open recipe" style={{ border: `1px solid ${C.hair}`, background: "none", cursor: "pointer", color: C.soft, borderRadius: 7, padding: 6, display: "flex" }}><BookOpen size={15} /></button>
                    </div>
                  </Row>
                );
              })}
            </section>
          </>
        ) : (
          <section style={{ paddingBottom: 40 }}>
            {week.map((w) => {
              const meals = staged.filter((s) => s.day === w.key);
              return (
                <div key={w.key} style={{ borderBottom: `1px solid ${C.line}` }}>
                  <div style={{ display: "flex", alignItems: "center", gap: 10, padding: "12px 20px 6px" }}>
                    <span style={{ fontFamily: MONO, fontSize: 12, fontWeight: 600, letterSpacing: ".08em", color: w.isToday ? C.greenDeep : C.ink }}>{w.dow} {w.date}</span>
                    {w.isToday && <span style={{ fontFamily: MONO, fontSize: 9, color: C.paper, background: C.gold, padding: "1px 6px", borderRadius: 4, letterSpacing: ".1em" }}>TODAY</span>}
                    <span style={{ marginLeft: "auto", fontFamily: MONO, fontSize: 11, color: C.faint }}>{meals.length || "—"}</span>
                  </div>
                  <div style={{ padding: "0 20px 12px" }}>
                    {meals.length === 0 ? (
                      <div style={{ color: C.faint, fontSize: 14, padding: "4px 0 6px" }}>No meals planned</div>
                    ) : meals.map((s) => {
                      const r = recById(s.recipeId); if (!r) return null;
                      return (
                        <div key={s.eid} style={{ display: "flex", alignItems: "center", gap: 10, padding: "6px 0" }}>
                          {(r.img || r.grad) ? <Thumb r={r} size={24} /> : <Bullet filled />}
                          <span style={{ fontSize: 15, fontWeight: 500 }}>{r.name}</span>
                          <span style={{ marginLeft: "auto", fontFamily: MONO, fontSize: 10, color: C.faint }}>{r.min}m</span>
                          <button onClick={() => setOpenId(r.id)} aria-label="open recipe" style={{ border: "none", background: "none", cursor: "pointer", color: C.faint, display: "flex" }}><BookOpen size={15} /></button>
                        </div>
                      );
                    })}
                  </div>
                </div>
              );
            })}
            {unassigned > 0 && <div style={{ padding: "14px 20px", color: C.gold, fontFamily: MONO, fontSize: 12 }}>{unassigned} staged meal{unassigned !== 1 ? "s" : ""} still need a day.</div>}
          </section>
        )}

        {openRecipe && <Detail r={openRecipe} week={week} onClose={() => setOpenId(null)} onStage={stage} update={update} />}
      </div>
    </div>
  );
}
