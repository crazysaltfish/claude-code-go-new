import { $, main, int, str, bind, download } from "./helpers.js";
const voices = ["底鼓", "军鼓", "踩镲", "拍手", "低音", "铃音"];
const colors = [
  "#c3fa76",
  "#ffa68a",
  "#79dada",
  "#ffcc78",
  "#b7a1ff",
  "#ff92c4",
];
const presets = [
  {
    name: "夜行列车",
    bpm: 104,
    swing: 24,
    tracks: [
      "1000001010000100",
      "0000100000001000",
      "1010101110101010",
      "0000100000001010",
      "1001000010100100",
      "0010000100000010",
    ],
  },
  {
    name: "日落四拍",
    bpm: 124,
    swing: 6,
    tracks: [
      "1000100010001000",
      "0000100000001000",
      "0010001000100010",
      "0000100000011000",
      "0010001000100011",
      "1000010000100010",
    ],
  },
  {
    name: "雨后漫步",
    bpm: 78,
    swing: 46,
    tracks: [
      "1000000100100000",
      "0000100000001000",
      "1010101010101011",
      "0000000000001000",
      "1000000110000000",
      "1001000000100100",
    ],
  },
];
export const initial = presets[0],
  action = "导出 WAV",
  hint = "试试「换成 90 BPM 的慵懒嘻哈」";
export const valid = (d) =>
  d &&
  str(d.name, 32) &&
  int(d.bpm, 60, 180) &&
  int(d.swing, 0, 60) &&
  Array.isArray(d.tracks) &&
  d.tracks.length === 6 &&
  d.tracks.every((t) => typeof t === "string" && /^[01]{16}$/.test(t));
const muted = new Set();
let audio, timer, step, next, pattern, frame;
const queue = [];
function hit(ctx, i, time, s) {
  const gain = ctx.createGain();
  gain.connect(ctx.destination);
  const length = [0.34, 0.16, 0.055, 0.11, 0.23, 0.35][i];
  let src;
  if (i === 0 || i > 3) {
    src = ctx.createOscillator();
    src.type = i === 4 ? "triangle" : "sine";
    const note = [55, 65.41, 73.42, 49][Math.floor(s / 4)];
    src.frequency.setValueAtTime(
      i === 0 ? 155 : i === 4 ? note : note * [8, 12, 16, 12][s % 4],
      time,
    );
    if (!i) src.frequency.exponentialRampToValueAtTime(43, time + 0.095);
  } else {
    src = ctx.createBufferSource();
    const buffer = ctx.createBuffer(
      1,
      Math.ceil(ctx.sampleRate * length),
      ctx.sampleRate,
    );
    const samples = buffer.getChannelData(0);
    let seed = 23 + s;
    for (let j = 0; j < samples.length; j++)
      samples[j] = (seed = (seed * 16807) % 2147483647) / 1073741824 - 1;
    src.buffer = buffer;
    const filter = ctx.createBiquadFilter();
    filter.type = i === 2 ? "highpass" : "bandpass";
    filter.frequency.value = [0, 1450, 7100, 2400][i];
    src.connect(filter);
    filter.connect(gain);
  }
  if (!src.buffer) src.connect(gain);
  const level = [0.45, 0.27, 0.13, 0.21, 0.21, 0.11][i];
  gain.gain.setValueAtTime(0.0001, time);
  gain.gain.linearRampToValueAtTime(level, time + 0.003);
  gain.gain.exponentialRampToValueAtTime(0.0001, time + length);
  src.start(time);
  src.stop(time + length);
}
function schedule(ctx, d, s, time) {
  d.tracks.forEach((t, i) => {
    if (t[s] === "1" && !muted.has(i)) hit(ctx, i, time, s);
  });
  return (15 / d.bpm) * (1 + ((s % 2 ? -1 : 1) * d.swing) / 150);
}
function tick() {
  if (next < audio.currentTime - 0.1) next = audio.currentTime + 0.01;
  while (next < audio.currentTime + 0.12) {
    queue.push({ time: next, step });
    next += schedule(audio, pattern, step, next);
    step = (step + 1) % 16;
  }
}
function cursor() {
  while (queue.length && queue[0].time <= audio.currentTime) {
    const s = queue.shift().step;
    document
      .querySelectorAll(".now")
      .forEach((el) => el.classList.remove("now"));
    document
      .querySelectorAll('[data-step="' + s + '"]')
      .forEach((el) => el.classList.add("now"));
    $("#counter").textContent = String(s + 1).padStart(2, "0");
  }
  frame = requestAnimationFrame(cursor);
}
function stop() {
  clearInterval(timer);
  cancelAnimationFrame(frame);
  queue.length = 0;
  audio?.close();
  audio = null;
  document.querySelectorAll(".now").forEach((el) => el.classList.remove("now"));
  if ($("#play")) {
    $("#play").textContent = "▶ 播放";
    $("#counter").textContent = "01";
  }
}
window.addEventListener("pagehide", stop);
document.addEventListener("visibilitychange", () => {
  if (document.hidden) stop();
});
new IntersectionObserver((entries) => {
  if (!entries[0].isIntersecting && audio) stop();
}).observe(document.body);
function toggle() {
  if (audio) {
    stop();
    return;
  }
  audio = new AudioContext();
  audio.resume();
  step = 0;
  next = audio.currentTime + 0.04;
  tick();
  timer = setInterval(tick, 24);
  cursor();
  $("#play").textContent = "■ 停止";
}
export async function output(d) {
  const rate = 44100,
    n = Math.round((rate * 240) / d.bpm);
  const ctx = new OfflineAudioContext(1, n * 2, rate);
  let time = 0;
  for (let i = 0; i < 32; i++) time += schedule(ctx, d, i % 16, time);
  const samples = (await ctx.startRendering()).getChannelData(0);
  const wav = new DataView(new ArrayBuffer(44 + n * 2));
  function word(at, v) {
    wav.setUint16(at, v, true);
  }
  function long(at, v) {
    wav.setUint32(at, v, true);
  }
  function tag(at, v) {
    [...v].forEach((c, i) => wav.setUint8(at + i, c.charCodeAt(0)));
  }
  tag(0, "RIFF");
  long(4, 36 + n * 2);
  tag(8, "WAVEfmt ");
  long(16, 16);
  word(20, 1);
  word(22, 1);
  long(24, rate);
  long(28, rate * 2);
  word(32, 2);
  word(34, 16);
  tag(36, "data");
  long(40, n * 2);
  for (let i = 0; i < n; i++)
    wav.setInt16(
      44 + i * 2,
      Math.max(-1, Math.min(1, samples[n + i])) * 32767,
      true,
    );
  download(new Blob([wav], { type: "audio/wav" }), "pulse-" + d.bpm + ".wav");
}
export function render(d, edit) {
  pattern = d;
  main.innerHTML = `<div class="tabs"></div><section>
 <div class="row"><input id="track" required maxlength="32" aria-label="曲名"><button class="primary" id="play" data-listen></button></div>
 <div class="transport"><div><b id="counter">01</b><small> / 16</small></div>
 <label><span>速度　<output id="tempo"></output></span><input id="bpm" min="60" max="180" type="range"></label>
 <label><span>摇摆　<output id="feel"></output></span><input id="swing" min="0" max="60" type="range"></label></div>
 <div id="grid"><small>音轨</small></div></section>
 <div class="row between"><small>点音轨静音，点方格编曲 · 导出遵循静音设置</small><button id="clear">清空节拍</button></div>`;
  presets.forEach((p) => {
    const b = document.createElement("button");
    b.textContent = p.name;
    b.onclick = () => {
      muted.clear();
      edit((x) => Object.assign(x, p));
      render(p, edit);
    };
    if (p.name === d.name) b.className = "chosen";
    $(".tabs").append(b);
  });
  bind("#track", d.name, (v) => edit((x) => (x.name = v), false));
  $("#play").textContent = audio ? "■ 停止" : "▶ 播放";
  $("#play").onclick = toggle;
  $("#clear").onclick = () => edit((x) => x.tracks.fill("0".repeat(16)));
  for (const k of ["bpm", "swing"]) {
    const el = bind("#" + k, d[k], (v) => edit((x) => (x[k] = +v)));
    el.oninput = () => {
      pattern = { ...pattern, [k]: +el.value };
      $(k === "bpm" ? "#tempo" : "#feel").textContent =
        el.value + (k === "bpm" ? " BPM" : "%");
    };
    el.oninput();
  }
  const grid = $("#grid");
  for (let s = 0; s < 16; s++) {
    const n = document.createElement("small");
    n.textContent = s % 4 ? "·" : s / 4 + 1;
    n.dataset.step = s;
    grid.append(n);
  }
  voices.forEach((voice, i) => {
    const label = document.createElement("button");
    label.textContent = voice;
    label.style.color = colors[i];
    label.className = "voice";
    label.setAttribute("aria-pressed", muted.has(i));
    label.onclick = () => {
      if (muted.has(i)) muted.delete(i);
      else muted.add(i);
      render(pattern, edit);
    };
    grid.append(label);
    for (let s = 0; s < 16; s++) {
      const b = document.createElement("button");
      b.style.setProperty("--tone", colors[i]);
      b.dataset.step = s;
      b.className = "pad" + (muted.has(i) ? " muted" : "");
      b.setAttribute("aria-label", voice + " 第" + (s + 1) + "步");
      b.setAttribute("aria-pressed", d.tracks[i][s] === "1");
      b.onclick = () =>
        edit((x) => {
          const line = [...x.tracks[i]];
          line[s] = line[s] === "1" ? "0" : "1";
          x.tracks[i] = line.join("");
        });
      grid.append(b);
    }
  });
}
