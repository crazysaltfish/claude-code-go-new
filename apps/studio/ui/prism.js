import { $, main, int, str, bind, download } from "./helpers.js";
export const initial = {
  title: "下一场团队共创，去哪里？",
  options: ["湖畔营地", "城市天台", "山间小院"],
  criteria: [
    { label: "交通便利", weight: 7, scores: [6, 10, 5] },
    { label: "预算友好", weight: 6, scores: [8, 7, 6] },
    { label: "环境氛围", weight: 9, scores: [9, 6, 10] },
    { label: "活动空间", weight: 8, scores: [9, 6, 8] },
  ],
};
const colors = [
  "#584adf",
  "#ff9572",
  "#23b7a6",
  "#e4ba48",
  "#ac79da",
  "#4698da",
  "#db597a",
];
export const action = "导出 CSV",
  hint = "试试「比较远程、混合和坐班三种模式」";
const unique = (names) =>
  new Set(names.map((n) => n.trim())).size === names.length;
export function valid(d) {
  return (
    d &&
    str(d.title, 48) &&
    Array.isArray(d.options) &&
    int(d.options.length, 2, 5) &&
    d.options.every((n) => str(n, 16)) &&
    unique(d.options) &&
    Array.isArray(d.criteria) &&
    int(d.criteria.length, 2, 7) &&
    d.criteria.every(
      (c) =>
        c &&
        Object.keys(c).length === 3 &&
        str(c.label, 16) &&
        int(c.weight, 1, 10) &&
        Array.isArray(c.scores) &&
        c.scores.length === d.options.length &&
        c.scores.every((s) => int(s, 1, 10)),
    ) &&
    unique(d.criteria.map((c) => c.label))
  );
}
export function rank(d) {
  const total = d.criteria.reduce((sum, c) => sum + c.weight, 0);
  return d.options
    .map((name, i) => {
      const parts = d.criteria.map((c) => (c.weight * c.scores[i]) / total);
      return { name, i, parts, value: parts.reduce((a, b) => a + b, 0) };
    })
    .sort((a, b) => b.value - a.value);
}
export function output(d) {
  const rows = [
    [d.title],
    ["指标", "权重", ...d.options],
    ...d.criteria.map((c) => [c.label, c.weight, ...c.scores]),
    [
      "加权得分",
      "",
      ...rank(d)
        .sort((a, b) => a.i - b.i)
        .map((r) => r.value.toFixed(2)),
    ],
  ];
  const csv = rows
    .map((row) =>
      row
        .map(
          (v) =>
            '"' +
            String(v)
              .replace(/^([\s]*[=+@-])/, "'$1")
              .replaceAll('"', '""') +
            '"',
        )
        .join(","),
    )
    .join("\r\n");
  download(
    new Blob(["\uFEFF" + csv], { type: "text/csv;charset=utf-8" }),
    "prism.csv",
  );
}
function chart(d) {
  const rows = rank(d);
  $("#bars").replaceChildren();
  rows.forEach((r, index) => {
    const line = document.createElement("div");
    line.innerHTML = '<span></span><div class="bar"></div><b></b>';
    line.firstChild.textContent = index + 1 + "  " + r.name;
    line.lastChild.textContent = r.value.toFixed(2);
    r.parts.forEach((p, i) => {
      const segment = document.createElement("i");
      segment.style.width = p * 10 + "%";
      segment.style.background = colors[i];
      segment.title = d.criteria[i].label + " · " + p.toFixed(2);
      line.children[1].append(segment);
    });
    $("#bars").append(line);
  });
  const [a, b] = rows;
  const diff = a.parts.map((p, i) => p - b.parts[i]);
  const best = diff.indexOf(Math.max(...diff));
  $("#insight").textContent =
    a.value - b.value < 0.005
      ? a.name + " 与 " + b.name + " 并列第一"
      : a.name +
        " 领先 " +
        b.name +
        " " +
        (a.value - b.value).toFixed(2) +
        " 分，最大优势来自「" +
        d.criteria[best].label +
        "」";
}
function newName(prefix, list) {
  let i = list.length + 1;
  while (list.includes(prefix + i)) i++;
  return prefix + i;
}
export function render(d, edit) {
  const draft = structuredClone(d);
  main.innerHTML = `<input id="question" maxlength="48" required aria-label="决策主题">
 <section class="result"><div class="row between"><h3>加权排名</h3><small>满分 10 分</small></div><div id="bars"></div><div id="insight"></div></section>
 <div class="row between"><h3>比较维度</h3><div class="row"><button id="addOpt">＋ 方案</button><button id="addRow">＋ 指标</button></div></div>
 <p><small>权重越大越重要，评分越高越好。示例与 AI 评分均可修改。</small></p>
 <section id="matrix"><div id="cells"><small>指标 / 权重</small></div></section>`;
  bind("#question", d.title, (v) => edit((x) => (x.title = v), false));
  const grid = $("#cells");
  grid.style.gridTemplateColumns =
    "minmax(97px,1.4fr) repeat(" + d.options.length + ",minmax(68px,1fr))";
  const add = (html) => {
    const cell = document.createElement("div");
    cell.innerHTML = html;
    grid.append(cell);
    return cell;
  };
  $("#addOpt").disabled = d.options.length === 5;
  $("#addOpt").onclick = () =>
    edit((x) => {
      x.options.push(newName("方案", x.options));
      x.criteria.forEach((c) => c.scores.push(5));
    });
  $("#addRow").disabled = d.criteria.length === 7;
  $("#addRow").onclick = () =>
    edit((x) =>
      x.criteria.push({
        label: newName(
          "指标",
          x.criteria.map((c) => c.label),
        ),
        weight: 5,
        scores: x.options.map(() => 5),
      }),
    );
  d.options.forEach((n, i) => {
    const cell = add(
      '<input required maxlength="16" id="opt' +
        i +
        '"><button title="删除方案">×</button>',
    );
    const el = bind("#opt" + i, n, (v) => {
      draft.options[i] = v;
      edit((x) => (x.options[i] = v), false);
      if (valid(draft)) chart(draft);
    });
    el.setAttribute("aria-label", "方案" + (i + 1));
    const b = cell.lastChild;
    b.disabled = d.options.length === 2;
    b.onclick = () =>
      edit((x) => {
        x.options.splice(i, 1);
        x.criteria.forEach((c) => c.scores.splice(i, 1));
      });
  });
  d.criteria.forEach((c, i) => {
    const cell =
      add(`<div class="row"><input required maxlength="16" id="label${i}"><button title="删除指标">×</button></div>
 <div class="row"><input type="range" min="1" max="10" id="weight${i}"><output></output></div>`);
    cell.style.setProperty("--tone", colors[i]);
    const el = bind("#label" + i, c.label, (v) => {
      draft.criteria[i].label = v;
      edit((x) => (x.criteria[i].label = v), false);
      if (valid(draft)) chart(draft);
    });
    el.setAttribute("aria-label", "指标" + (i + 1));
    const b = cell.querySelector("button");
    b.disabled = d.criteria.length === 2;
    b.onclick = () => edit((x) => x.criteria.splice(i, 1));
    const slider = bind("#weight" + i, c.weight, (v) =>
      edit((x) => (x.criteria[i].weight = +v), false),
    );
    slider.setAttribute("aria-label", c.label + "权重");
    const out = cell.querySelector("output");
    out.textContent = c.weight;
    slider.oninput = () => {
      draft.criteria[i].weight = +slider.value;
      out.textContent = slider.value;
      chart(draft);
    };
    c.scores.forEach((score, j) => {
      const select = add("<select></select>").firstChild;
      select.setAttribute("aria-label", d.options[j] + " " + c.label);
      for (let n = 1; n <= 10; n++) select.add(new Option(n, n));
      select.value = score;
      function tint() {
        select.style.background =
          "rgb(85 69 224 / " + Number(select.value) * 2.6 + "%)";
      }
      tint();
      select.onchange = () => {
        draft.criteria[i].scores[j] = +select.value;
        tint();
        chart(draft);
        edit((x) => (x.criteria[i].scores[j] = +select.value), false);
      };
    });
  });
  chart(d);
}
