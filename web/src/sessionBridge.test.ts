import { afterEach, expect, it, vi } from "vitest";
import { connectParentSession } from "./sessionBridge";
import { hasKey, setKey } from "./api";
const originalParent = window.parent;
afterEach(()=>{Object.defineProperty(window,"parent",{value:originalParent,configurable:true});setKey("");vi.useRealTimers();});
it("accepts only matching same-origin parent replies and stores nothing",()=>{
 vi.useFakeTimers();
 const parent={postMessage:vi.fn()};Object.defineProperty(window,"parent",{value:parent,configurable:true});
 const cleanup=connectParentSession();const nonce=parent.postMessage.mock.calls[0][0].nonce;
 const data={type:"codedaptive:quota-router:session-response",nonce,key:"test-only-key"};
 for(const event of [new MessageEvent("message",{source:parent as unknown as Window,origin:"https://other.example",data}),new MessageEvent("message",{source:window,origin:window.location.origin,data}),new MessageEvent("message",{source:parent as unknown as Window,origin:window.location.origin,data:{...data,nonce:"wrong"}})]){window.dispatchEvent(event);expect(hasKey()).toBe(false);}
 window.dispatchEvent(new MessageEvent("message",{source:parent as unknown as Window,origin:window.location.origin,data}));expect(hasKey()).toBe(true);
 expect(JSON.stringify(localStorage)).not.toContain("test-only-key");expect(JSON.stringify(sessionStorage)).not.toContain("test-only-key");cleanup();
});
it("does not request a parent session when opened standalone",()=>{const cleanup=connectParentSession();expect(hasKey()).toBe(false);cleanup();});
