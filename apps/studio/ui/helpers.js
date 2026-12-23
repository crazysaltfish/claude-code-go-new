export const $ = (s) => document.querySelector(s);
export const main = $("main");
export const int = (x, min, max) => Number.isInteger(x) && x >= min && x <= max;
export const str = (x, max, optional = false) =>
  typeof x === "string" && x.length <= max && (optional || !!x.trim());
export function download(blob, name) {
  const a = document.createElement("a");
  a.href = URL.createObjectURL(blob);
  a.download = name;
  a.click();
  setTimeout(() => URL.revokeObjectURL(a.href), 30000);
}
export function bind(selector, value, change) {
  const el = $(selector);
  el.value = value;
  el.onchange = () => {
    if (el.checkValidity() && (!el.required || el.value.trim())) {
      value = el.value.trim();
      el.value = value;
      change(value);
    } else {
      el.value = value;
      el.dispatchEvent(new Event("input"));
    }
  };
  return el;
}
