// Frontend access to the Go-authoritative listing/render. Thin async wrappers,
// matching history.js: components never import wailsjs directly. These throw,
// so the viewer renders the failure inline instead of a blank pane — each one
// is a refusal worth reading.
import {
  ListProjectDocs, RenderProjectDoc, OpenProjectDoc, ListSessionDocs,
  DocHelperRun, DocHelperCancel, DocHelperState,
} from "../../wailsjs/go/main/App.js";
import { EventsOn } from "../../wailsjs/runtime/runtime.js";

export async function listProjectDocs(root) { return await ListProjectDocs(root); }
export async function renderProjectDoc(root, rel) { return await RenderProjectDoc(root, rel); }
export async function openProjectDoc(root, rel) { return await OpenProjectDoc(root, rel); }
export async function listSessionDocs(windowID) { return await ListSessionDocs(windowID); }
export async function docHelperRun(root, rel, action, modelID, question) {
  return await DocHelperRun(root, rel, action, modelID, question ?? "");
}
export async function docHelperCancel(id) { return await DocHelperCancel(id); }
export async function docHelperState(root, rel) { return await DocHelperState(root, rel); }

// Subscribes to helper completion; returns an unsubscribe (a no-op if the
// runtime is unavailable, e.g. under a plain browser).
export function onDocHelperDone(cb) {
  try {
    const off = EventsOn("dochelper:done", cb);
    return typeof off === "function" ? off : () => {};
  } catch {
    return () => {};
  }
}
