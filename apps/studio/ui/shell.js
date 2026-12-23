import { $, main } from "./helpers.js";
const undo = [],
  redo = [];
let inputVersion = 0;
main.addEventListener("input", () => inputVersion++);
let editor,
  data,
  revision,
  saving = false,
  pending,
  preview,
  request;
const copy = structuredClone;
const status = $("#status");
function error(msg = "") {
  $("#error").textContent = msg;
  $("#error").hidden = !msg;
}
async function api(path, method = "GET", body, signal) {
  const r = await fetch(path, {
    method,
    body: JSON.stringify(body),
    signal,
    keepalive: method === "PUT",
    headers: { "Content-Type": "application/json", "X-App-View": window.name },
  });
  if (!r.ok) throw Error(await r.text());
  return r.json();
}
async function save() {
  pending = data;
  if (saving) return;
  saving = true;
  status.textContent = "保存中";
  status.onclick = null;
  try {
    while (pending) {
      const current = pending;
      pending = null;
      revision = (await api("document", "PUT", { revision, data: current }))
        .revision;
    }
    status.textContent = "已保存";
  } catch (e) {
    status.textContent = "重试保存";
    status.onclick = save;
    error(e.message);
  } finally {
    saving = false;
  }
}
function draw() {
  $("#undo").disabled = !undo.length || !!preview;
  $("#redo").disabled = !redo.length || !!preview;
  $("#review").hidden = !preview;
  $("form").hidden = !!preview;
  editor.render(preview || data, edit);
  main.querySelectorAll("input,button,select").forEach((el) => {
    if (preview && !el.hasAttribute("data-listen")) el.disabled = true;
  });
}
function edit(change, refresh = true) {
  if (preview) return;
  const next = copy(data);
  change(next);
  if (!editor.valid(next)) {
    error("请检查输入，名称不能为空或重复");
    draw();
    return;
  }
  error();
  if (JSON.stringify(data) === JSON.stringify(next)) return;
  undo.push(data);
  if (undo.length > 60) undo.shift();
  redo.length = 0;
  data = next;
  if (refresh) draw();
  else {
    $("#undo").disabled = false;
    $("#redo").disabled = true;
  }
  save();
}
function travel(from, to) {
  if (!from.length || preview) return;
  to.push(data);
  data = from.pop();
  draw();
  save();
}
$("#undo").onclick = () => travel(undo, redo);
$("#redo").onclick = () => travel(redo, undo);
$("#export").onclick = async () => {
  try {
    await editor.output(preview || data);
  } catch (e) {
    error(e.message);
  }
};
$("#reject").onclick = () => {
  preview = null;
  draw();
};
$("#accept").onclick = () => {
  const proposal = preview;
  preview = null;
  edit((d) => Object.assign(d, proposal));
  draw();
  $("#prompt").value = "";
};
$("form").onsubmit = async (e) => {
  e.preventDefault();
  if (request) {
    request.abort();
    return;
  }
  const input = $("#prompt"),
    button = $("form button"),
    source = data,
    version = inputVersion;
  if (!input.value.trim()) return;
  request = new AbortController();
  input.disabled = true;
  button.textContent = "取消生成";
  error();
  try {
    const next = await api(
      "suggest",
      "POST",
      { prompt: input.value, data },
      request.signal,
    );
    if (data !== source || version !== inputVersion)
      throw Error("生成期间作品有变化，已保留手动修改，请重新生成");
    if (
      !editor.valid(next) ||
      Object.keys(next).length !== Object.keys(editor.initial).length
    )
      throw Error("AI 返回的参数不完整或超出范围，请重试");
    preview = next;
    draw();
  } catch (e) {
    if (e.name !== "AbortError") error(e.message);
  } finally {
    request = null;
    input.disabled = false;
    button.textContent = "✦ AI 修改";
  }
};
async function start() {
  const doc = await api("document");
  if (!["ink", "pulse", "prism"].includes(doc.id)) throw Error("未知应用");
  editor = await import("./" + doc.id + ".js");
  revision = doc.revision;
  data = doc.data ?? editor.initial;
  if (!editor.valid(data)) throw Error("无法识别已保存的作品");
  document.body.className = doc.id;
  document.title = $("#name").textContent = doc.name;
  status.textContent = doc.data ? "已保存" : "示例";
  $("#prompt").placeholder = editor.hint;
  $("#export").textContent = editor.action;
  $("footer").hidden = false;
  draw();
}
start().catch((e) => {
  status.textContent = "打开失败";
  error(e.message);
});
