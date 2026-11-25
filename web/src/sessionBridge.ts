import { setKey } from "./api";
const REQUEST = "codedaptive:quota-router:session-request";
const RESPONSE = "codedaptive:quota-router:session-response";

// Reuse only a same-origin Management Center parent session. Never persist it.
export function connectParentSession(): () => void {
  if (window.parent === window) return () => {};
  const nonce = crypto.randomUUID();
  const origin = window.location.origin;
  let timer: ReturnType<typeof setInterval>;
  let attempts = 0;
  const receive = (event: MessageEvent<unknown>) => {
    if (event.source !== window.parent || event.origin !== origin || !event.data || typeof event.data !== "object") return;
    const data = event.data as Record<string, unknown>;
    if (data.type !== RESPONSE || data.nonce !== nonce || typeof data.key !== "string" || !data.key) return;
    clearInterval(timer);
    window.removeEventListener("message", receive);
    setKey(data.key);
  };
  const send = () => {
    window.parent.postMessage({ type: REQUEST, nonce }, origin);
    if (++attempts >= 10) clearInterval(timer);
  };
  window.addEventListener("message", receive);
  timer = setInterval(send, 300);
  send();
  return () => {
    clearInterval(timer);
    window.removeEventListener("message", receive);
  };
}
