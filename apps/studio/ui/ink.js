import { $, main, bind, int, str, download } from "./helpers.js";
const palettes = [
  ["#f6e6c9", "#1a2932", "#fc4f24", "#156f79"],
  ["#161636", "#fbead8", "#ff8066", "#927efa"],
  ["#e0edf9", "#112870", "#2854ff", "#72c4ff"],
  ["#e6edce", "#133d31", "#e9a42f", "#3e8364"],
];
const styles = { peaks: "远山", orbit: "星轨", wave: "声场" };
export const initial = {
  title: "山海之间",
  subtitle: "BETWEEN TIDES  /  音乐与旷野",
  date: "09.12 — 09.14   海岸公园",
  art: "peaks",
  colors: palettes[0],
  seed: 37,
  density: 10,
};
export const action = "导出 PNG",
  hint = "试试「做一张紫色星轨爵士夜海报」";
export function valid(d) {
  return (
    d &&
    str(d.title, 28) &&
    str(d.subtitle, 60, true) &&
    str(d.date, 32, true) &&
    Object.hasOwn(styles, d.art) &&
    typeof d.art === "string" &&
    Array.isArray(d.colors) &&
    d.colors.length === 4 &&
    d.colors.every((c) => typeof c === "string" && /^#[a-f0-9]{6}$/i.test(c)) &&
    int(d.seed, 1, 999) &&
    int(d.density, 3, 24)
  );
}
export function output() {
  $("#poster").toBlob((b) => download(b, "ink.png"));
}
function paint(d) {
  const canvas = $("#poster"),
    c = canvas.getContext("2d");
  const [bg, fg, sun, sea] = d.colors;
  let state = d.seed;
  const rand = () => (state = (state * 16807) % 2147483647) / 2147483647;
  c.setTransform(2, 0, 0, 2, 0, 0);
  c.fillStyle = bg;
  c.fillRect(0, 0, 800, 1000);
  function type(text, x, y, size, weight = 500, align = "left", width = 690) {
    c.fillStyle = fg;
    c.textAlign = align;
    c.font =
      weight + " " + size + 'px "Helvetica Neue","PingFang SC",sans-serif';
    c.fillText(text, x, y, width);
  }
  function line(y) {
    c.fillStyle = fg;
    c.fillRect(50, y, 700, 2);
  }
  type("INK   /   " + d.art.toUpperCase(), 50, 60, 20, 700);
  type("Nº  " + String(d.seed).padStart(3, "0"), 750, 60, 20, 600, "right");
  line(82);
  type(d.title, 42, 221, 134, 900);
  type(d.subtitle, 53, 277, 30, 500);
  c.save();
  c.beginPath();
  c.rect(0, 311, 800, 556);
  c.clip();
  const pi = Math.PI;
  if (d.art === "peaks") {
    c.fillStyle = sun;
    c.beginPath();
    c.arc(490 + Math.sin(d.seed) * 125, 526, 186, 0, 2 * pi);
    c.fill();
    for (let i = 0; i < d.density; i++) {
      const k = i / (d.density - 1),
        phase = rand() * 6;
      c.beginPath();
      c.moveTo(0, 900);
      for (let x = 0; x <= 800; x += 2) {
        let y =
          550 +
          278 * k +
          61 * Math.sin(x / 147 + phase) +
          26 * Math.cos(x / 49 + phase);
        for (let n = 1; n <= 6; n++)
          y += (16 / n) * Math.sin(x / Math.pow(2, n) + n * phase);
        c.lineTo(x, y);
      }
      c.lineTo(800, 950);
      c.closePath();
      c.fillStyle = k < 0.65 ? sea : fg;
      c.globalAlpha = 0.24 + 0.76 * k;
      c.fill();
      c.globalAlpha = 1;
      c.lineWidth = 1.3;
      c.strokeStyle = bg;
      c.stroke();
    }
  } else {
    c.translate(400, 590);
    c.rotate(Math.sin(d.seed) * 0.35);
    if (d.art === "orbit") {
      for (let i = 0; i < d.density * 3; i++) {
        c.beginPath();
        c.ellipse(0, 0, 314, 96 + i * 1.7, i * 0.052, 0, pi * 2);
        c.lineWidth = 3;
        c.strokeStyle = i % 4 ? sea : fg;
        c.stroke();
      }
      c.beginPath();
      c.arc(0, 0, 90, 0, 2 * pi);
      c.fillStyle = sun;
      c.fill();
    } else {
      for (let i = 0; i < d.density * 7; i++) {
        const k = i / (d.density * 7);
        c.beginPath();
        for (let x = -530; x <= 530; x += 3)
          c.lineTo(
            x,
            (k - 0.5) * 370 +
              130 * Math.sin(x / 95 + k * 5) +
              40 * Math.cos(x / 47 + d.seed),
          );
        c.strokeStyle = k < 0.5 ? sun : sea;
        c.lineWidth = 3;
        c.stroke();
      }
    }
  }
  c.restore();
  line(901);
  type(d.date, 50, 958, 29, 650, "left", 530);
  for (let i = 0; i < 39; i++)
    c.fillRect(615 + i * 3.4, 925, 1 + rand() * 2, 35);
  c.globalAlpha = 0.13;
  for (let i = 0; i < 64000; i++) {
    c.fillStyle = i % 2 ? "#fff" : "#000";
    c.fillRect(rand() * 800, rand() * 1000, 1, 1);
  }
  c.globalAlpha = 1;
}
export function render(d, edit) {
  main.innerHTML = `<div class="proof"><canvas id="poster" width="1600" height="2000" aria-label="海报预览"></canvas><small>4 : 5　 /　1600 × 2000 PX</small></div>
 <section class="tools"><div class="row between"><h3>构图</h3><button id="shuffle">↻ 换个变体</button></div>
 <div class="tabs"></div>
 <label>层次 <input type="range" min="3" max="24" id="density"></label>
 <h3>配色</h3><div class="row palettes"></div><div class="row colors"></div>
 <label>主标题<input id="title" maxlength="28" required></label>
 <label>副标题<input id="subtitle" maxlength="60"></label>
 <label>时间与地点<input id="date" maxlength="32"></label></section>`;
  for (const [art, name] of Object.entries(styles)) {
    const b = document.createElement("button");
    b.textContent = name;
    if (d.art === art) b.className = "chosen";
    b.onclick = () => edit((x) => (x.art = art));
    $(".tabs").append(b);
  }
  $("#shuffle").onclick = () =>
    edit(
      (x) => (x.seed = ((x.seed + Math.floor(Math.random() * 998)) % 999) + 1),
    );
  palettes.forEach((colors, i) => {
    const b = document.createElement("button");
    b.title = ["日落", "夜幕", "冰川", "松林"][i];
    b.style.background =
      "linear-gradient(115deg," +
      colors
        .map((c, j) => c + " " + j * 25 + "% " + (j + 1) * 25 + "%")
        .join(",") +
      ")";
    b.onclick = () => edit((x) => (x.colors = colors));
    $(".palettes").append(b);
  });
  const draft = structuredClone(d);
  d.colors.forEach((color, i) => {
    const el = document.createElement("input");
    el.type = "color";
    el.value = color;
    el.title = ["纸张", "文字", "主色", "辅助色"][i];
    el.oninput = () => {
      draft.colors[i] = el.value;
      paint(draft);
    };
    el.onchange = () => edit((x) => (x.colors[i] = el.value), false);
    $(".colors").append(el);
  });
  for (const key of ["title", "subtitle", "date", "density"]) {
    const value = (v) => (key === "density" ? Number(v) : v);
    const el = bind("#" + key, d[key], (v) =>
      edit((x) => (x[key] = value(v)), false),
    );
    el.oninput = () => {
      draft[key] = value(el.value.trim() || (key === "title" ? d.title : ""));
      paint(draft);
    };
  }
  paint(d);
}
