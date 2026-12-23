"use strict";
const $ = (id) => document.getElementById(id);
const fmt = (n) => n.toLocaleString("zh-CN", { maximumFractionDigits: 1 });
const fields = ["workers", "capacity", "minutes"];
let current,
  saved,
  proposal,
  expanded = false,
  selected,
  seq = 0,
  timer,
  request;
const el = (tag, text) => {
  const node = document.createElement(tag);
  node.textContent = text;
  return node;
};
function svg(tag, attrs) {
  const node = document.createElementNS("http://www.w3.org/2000/svg", tag);
  for (const [k, v] of Object.entries(attrs)) node.setAttribute(k, v);
  return node;
}
function chart({ snapshot: s, report: r, plan: p }) {
  const actual = r.current.curve;
  const base = actual.map((_, i) =>
    s.parts.reduce(
      (sum, part) =>
        sum + Math.max(0, part.lag + (part.in - part.out) * i * p.minutes * 2),
      0,
    ),
  );
  const max = Math.max(1, ...base, ...actual);
  const path = (arr) =>
    arr
      .map(
        (value, i) =>
          (i ? "L" : "M") + i * 20 + " " + (125 - (116 * value) / max),
      )
      .join(" ");
  const graph = svg("svg", {
    viewBox: "-4 0 608 130",
    preserveAspectRatio: "none",
    role: "img",
    "aria-label": "采样趋势与模拟积压曲线",
  });
  const gradient = svg("linearGradient", {
    id: "wash",
    x1: 0,
    x2: 0,
    y1: 0,
    y2: 1,
  });
  for (const [offset, opacity] of [
    [0, 0.36],
    [1, 0],
  ])
    gradient.append(
      svg("stop", { offset, "stop-color": "#58edcc", "stop-opacity": opacity }),
    );
  graph.append(gradient);
  for (let y = 9; y <= 125; y += 29)
    graph.append(svg("path", { d: "M0 " + y + "H600", stroke: "#ffffff22" }));
  for (let x = 0; x <= 600; x += 100)
    graph.append(svg("path", { d: "M" + x + " 9V125", stroke: "#ffffff10" }));
  graph.append(
    svg("path", { d: path(actual) + "L600 125H0Z", fill: "url(#wash)" }),
  );
  for (const [values, color, dash] of [
    [base, "#ffb583", "6 5"],
    [actual, "#61f4ce", "none"],
  ]) {
    graph.append(
      svg("path", {
        d: path(values),
        stroke: color,
        fill: "none",
        "stroke-width": 2.5,
        "stroke-dasharray": dash,
        "vector-effect": "non-scaling-stroke",
      }),
    );
    graph.append(
      svg("circle", {
        cx: 600,
        cy: 125 - (116 * values.at(-1)) / max,
        r: 4,
        fill: color,
      }),
    );
  }
  $("plot").replaceChildren(graph);
  const axis = () => ($("time").textContent = p.minutes + " 分钟后");
  axis();
  graph.onpointermove = (e) => {
    const rect = graph.getBoundingClientRect();
    const i = Math.min(
      30,
      Math.max(0, Math.round(((e.clientX - rect.left) * 30) / rect.width)),
    );
    $("time").textContent =
      fmt((i * p.minutes) / 30) +
      " 分 · 趋势 " +
      fmt(base[i]) +
      " / 模拟 " +
      fmt(actual[i]);
  };
  graph.onpointerleave = axis;
}
function partitions() {
  const { snapshot: s, report: r } = current;
  $("partcount").textContent = s.parts.length + " 个分区";
  $("sample").textContent =
    "采样间隔 " +
    fmt(s.seconds) +
    " 秒，第二次快照识别到 " +
    (s.observed || "未知数量的") +
    " 个活跃实例。";
  const rows = [...s.parts].sort((a, b) => b.lag - a.lag);
  $("more").hidden = rows.length <= 6;
  $("more").textContent = expanded ? "收起" : "全部";
  $("bars").replaceChildren(
    ...rows.slice(0, expanded ? rows.length : 6).map((part) => {
      const b = el("button", "");
      b.className = "bar";
      const track = svg("svg", {
        viewBox: "0 0 100 10",
        preserveAspectRatio: "none",
      });
      track.append(
        svg("rect", {
          width: (part.lag / Math.max(1, r.hot.lag)) * 100,
          height: 10,
          fill: part.id === selected ? "#ee8656" : "#18ad91",
        }),
      );
      b.append(el("span", "P" + part.id), track, el("b", fmt(part.lag)));
      b.onclick = () => {
        selected = part.id;
        partitions();
      };
      return b;
    }),
  );
  const part = s.parts.find((p) => p.id === selected) || r.hot;
  $("detail").textContent =
    "P" +
    part.id +
    " · 写入 " +
    fmt(part.in) +
    "/秒 · 提交 " +
    fmt(part.out) +
    "/秒 · 占积压 " +
    fmt((part.lag * 100) / Math.max(1, r.lag)) +
    "%";
}
const eta = (f) =>
  f.eta_seconds < 0
    ? "无法追平"
    : f.eta_seconds === 0
      ? "无积压"
      : fmt(Math.ceil(f.eta_seconds / 6) / 10) + " 分钟追平";
function display(data) {
  current = data;
  const { actor, report: r, plan: p, snapshot: s, log, live } = data;
  $("history").textContent = actor + " · 只读";
  $("who").textContent = "宿主系统账号 · " + actor;
  $("records").replaceChildren(
    ...(log || []).map((x) =>
      el(
        "p",
        new Date(x.at).toLocaleString() + " · " + x.actor + " · " + x.action,
      ),
    ),
  );
  $("live").textContent = live
    ? "使用宿主预置的 Kafka 客户端配置。只读取指定组的位点。"
    : "未配置 Kafka 连接，可使用示例或导入快照。";
  $("sampleNow").hidden = !live;
  $("origin").textContent =
    s.source +
    (s.captured ? " · " + new Date(s.captured).toLocaleString() : "");
  $("lag").textContent = fmt(r.lag);
  $("in").textContent = fmt(r.in);
  $("out").textContent = fmt(r.out);
  $("trend").classList.toggle("grow", r.in > r.out);
  $("trend").textContent =
    (r.in > r.out ? "↗ 净增 " : r.in < r.out ? "↘ 净减 " : "持平 ") +
    fmt(Math.abs(r.in - r.out)) +
    " / 秒";
  $("scale").max = $("workers").max = s.parts.length;
  $("scale").value = p.workers;
  for (const k of fields) if (+$(k).value !== p[k]) $(k).value = p[k];
  const f = r.current;
  $("eta").textContent = eta(f);
  $("eta").classList.toggle("bad", f.eta_seconds < 0 || f.remaining > 0);
  $("remaining").textContent =
    p.minutes + " 分钟后剩 " + fmt(f.remaining) + " 条";
  $("minimum").textContent = r.minimum
    ? r.minimum === p.workers
      ? "当前已是达标的最少实例数"
      : "试用最低达标方案 · " + r.minimum + " 个实例 →"
    : "按当前单实例吞吐，仅调整实例数无法达标";
  const peak = s.parts.reduce((best, part) =>
    part.in > best.in ? part : best,
  );
  $("constraint").textContent =
    peak.in > p.capacity
      ? `P${peak.id} 每秒写入 ${fmt(peak.in)} 条，已超出单实例吞吐。增加实例也无法分摊该分区。`
      : `模拟中最慢的实例 #${f.bottleneck + 1} 每秒写入 ${fmt(f.peak_rate)} 条，${f.peak_rate > p.capacity ? "超出容量" : "剩余处理能力"} ${fmt(Math.abs(p.capacity - f.peak_rate))} 条/秒。`;
  $("minimum").disabled = !r.minimum || r.minimum === p.workers;
  partitions();
  chart(data);
}
function showReview(v) {
  const box = $("advice");
  box.hidden = !v;
  if (!v) return;
  box.replaceChildren(el("h2", "✦ 两组推演结果"), el("p", v.diagnosis));
  v.choices.forEach((f, i) => {
    const b = el(
      "button",
      (v.pick === i ? "推荐 · " : "") +
        f.workers +
        " 实例 × " +
        fmt(f.capacity) +
        "/秒 · " +
        eta(f) +
        " · 试用 →",
    );
    if (v.pick === i) b.className = "pick";
    b.onclick = () => {
      setPlan(f);
      simulate();
      $("hero").scrollIntoView({ behavior: "smooth" });
    };
    box.append(b);
  });
  box.append(
    el("p", v.reason),
    el("p", "验证 · " + v.verify),
    el("p", "回退 · " + v.rollback),
  );
}
function setPlan(p) {
  for (const k of fields) $(k).value = p[k];
}
function lock(busy) {
  for (const elem of document.querySelectorAll("input,textarea,button")) {
    if (
      elem.id === "review" ||
      elem.classList.contains("close") ||
      elem.id === "minimum"
    )
      continue;
    elem.disabled = busy;
  }
  $("review").textContent = busy ? "取消执行" : "✦ AI 诊断与复核";
}
async function run(action, extra = {}) {
  if (request) return;
  clearTimeout(timer);
  const version = ++seq;
  const dataDialog = $("data").open;
  const error = $(dataDialog ? "dataError" : "error");
  error.hidden = false;
  error.textContent = "";
  const plan = Object.fromEntries(fields.map((k) => [k, +$(k).value]));
  if (
    ["simulate", "save", "review"].includes(action) &&
    !fields.every((k) => $(k).checkValidity())
  ) {
    error.textContent = "请检查实例数、单实例吞吐和目标分钟数。";
    return;
  }
  const pending = action !== "simulate";
  if (pending) {
    request = new AbortController();
    lock(true);
  }
  if (action === "review")
    $("progress").textContent = "正在诊断、复算并复核，左侧可查看进度…";
  if (action === "sample") error.textContent = "只读采样中，等待第二次快照…";
  try {
    const options = { signal: request?.signal };
    if (action !== "state")
      Object.assign(options, {
        method: "POST",
        headers: {
          "Content-Type": "application/json",
          "X-App-View": window.name,
        },
        body: JSON.stringify({ revision: current.revision, plan, ...extra }),
      });
    const res = await fetch("api/" + action, options);
    if (!res.ok) throw Error(await res.text());
    const data = await res.json();
    if (version !== seq) return;
    if (!["simulate", "review"].includes(action)) saved = data.plan;
    if (!["simulate", "save"].includes(action)) {
      proposal = data.review;
      showReview(proposal);
      selected = data.report.hot.id;
      expanded = false;
    }
    if (proposal && proposal.choices[0].minutes !== data.plan.minutes) {
      proposal = null;
      showReview(null);
    }
    display(data);
    $("export").disabled = false;
    if (dataDialog) {
      $("data").close();
      $("before").value = $("after").value = "";
    }
    $("progress").textContent =
      action === "save" ? "已保存，Agent 可用 KafkaLag 读取该方案。" : "";
    if (action === "review")
      $("advice").scrollIntoView({ behavior: "smooth", block: "nearest" });
  } catch (e) {
    if (version !== seq) return;
    error.textContent = e.name === "AbortError" ? "已取消" : e.message;
    $("progress").textContent = "";
  } finally {
    if (pending) {
      request = null;
      lock(false);
    }
  }
}
function simulate() {
  if (request) return;
  $("export").disabled = true;
  ++seq;
  clearTimeout(timer);
  timer = setTimeout(() => run("simulate"), 90);
}
for (const k of fields) $(k).oninput = simulate;
$("scale").oninput = () => {
  $("workers").value = $("scale").value;
  simulate();
};
$("minimum").onclick = () => {
  if (!request) {
    $("workers").value = current.report.minimum;
    simulate();
  }
};
$("reset").onclick = () => {
  setPlan(saved);
  simulate();
};
$("save").onclick = () => run("save");
$("review").onclick = () => (request ? request.abort() : run("review"));
$("more").onclick = () => {
  expanded = !expanded;
  partitions();
};
$("change").onclick = () => {
  $("dataError").textContent = "";
  $("data").showModal();
};
$("history").onclick = () => $("log").showModal();
document
  .querySelectorAll(".close")
  .forEach((b) => (b.onclick = () => b.closest("dialog").close()));
for (const id of ["normal", "hot"]) $(id).onclick = () => run(id);
$("sampleNow").onclick = () => run("sample");
$("import").onclick = () =>
  run("import", {
    before: $("before").value,
    after: $("after").value,
    seconds: +$("seconds").value,
  });
$("export").onclick = () => {
  const { report: r, snapshot: s, plan: p } = current;
  const lines = [
    "# Relay · Kafka 积压推演",
    $("origin").textContent,
    "积压 " +
      fmt(r.lag) +
      " 条，写入 " +
      fmt(r.in) +
      "/秒，提交 " +
      fmt(r.out) +
      "/秒。",
    p.workers +
      " 个实例，每实例假设 " +
      p.capacity +
      " 条/秒，" +
      eta(r.current) +
      "。" +
      p.minutes +
      " 分钟后剩 " +
      fmt(r.current.remaining) +
      " 条。",
    $("constraint").textContent,
    $("assumption").textContent,
  ];
  if (proposal)
    lines.push(
      "## AI 复核",
      proposal.diagnosis,
      ...proposal.choices.map(
        (f) => f.workers + " × " + f.capacity + "/秒 · " + eta(f),
      ),
      proposal.reason,
      "验证 · " + proposal.verify,
      "回退 · " + proposal.rollback,
    );
  lines.push(
    "## 分区明细",
    "分区 | 积压 | 写入/秒 | 提交/秒\n---|---:|---:|---:\n" +
      s.parts
        .map((t) => [t.id, t.lag, fmt(t.in), fmt(t.out)].join("|"))
        .join("\n"),
  );
  const a = document.createElement("a");
  a.href = URL.createObjectURL(
    new Blob([lines.join("\n\n")], { type: "text/markdown" }),
  );
  a.download = "relay.md";
  a.click();
  setTimeout(() => URL.revokeObjectURL(a.href), 10000);
};
run("state");
