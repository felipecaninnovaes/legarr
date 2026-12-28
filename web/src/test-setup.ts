import "@testing-library/jest-dom/vitest";

afterEach(() => {
  vi.unstubAllGlobals();
});

// jsdom has <dialog> but not its methods. This is the part the tests need;
// focus and Esc are up to the browser.
HTMLDialogElement.prototype.showModal = function () {
  this.setAttribute("open", "");
};
HTMLDialogElement.prototype.close = function () {
  if (!this.hasAttribute("open")) return;
  this.removeAttribute("open");
  this.dispatchEvent(new Event("close"));
};
