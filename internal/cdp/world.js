// Runs in a fresh CDP isolated world, never in the page's JavaScript global.
(prefix) => {
  const refs = new Map(), ids = new WeakMap();
  let seq = 0;
  const ref = el => { let id=ids.get(el); if(!id){id=prefix+":"+(++seq);ids.set(el,id);refs.set(id,el);} return id; };
  const visible = el => {const r=el.getBoundingClientRect(),s=getComputedStyle(el);return r.width>0&&r.height>0&&s.visibility!=="hidden"&&s.display!=="none";};
  const node = id => {const el=refs.get(id);if(!el||!el.isConnected)throw Error("Stale or unknown element reference; observe again");return el;};
  const name = el => (el.getAttribute("aria-label") || (el.getAttribute("aria-labelledby")||"").split(/\s+/).map(id=>document.getElementById(id)?.textContent||"").join(" ").trim() || Array.from(el.labels||[]).map(e=>e.textContent).join(" ") || el.innerText || el.getAttribute("alt") || el.getAttribute("placeholder") || el.getAttribute("title") || "").trim().slice(0,300);
  const role = el => el.getAttribute("role") || ({A:"link",BUTTON:"button",INPUT:el.type==="checkbox"?"checkbox":el.type==="radio"?"radio":"textbox",TEXTAREA:"textbox",SELECT:"combobox",IFRAME:"frame"}[el.tagName] || el.tagName.toLowerCase());
  const describe = el => {const r=el.getBoundingClientRect();return {ref:ref(el),role:role(el),name:name(el),tag:el.tagName.toLowerCase(),disabled:!!el.disabled||el.getAttribute("aria-disabled")==="true",x:r.x,y:r.y,width:r.width,height:r.height};};
  const elements = (root, selector) => {
    const out=Array.from(root.querySelectorAll(selector));
    for(const el of root.querySelectorAll("*")){if(el.shadowRoot)out.push(...elements(el.shadowRoot,selector));}
    return out;
  };
  const point = (id, scroll=true) => {
    const el=node(id);if(el.disabled||el.getAttribute("aria-disabled")==="true")throw Error("Element disabled");
    if(scroll)el.scrollIntoView({block:"center",inline:"center",behavior:"instant"});
    if(!visible(el))throw Error("Element not visible");
    const r=el.getBoundingClientRect(),x=(Math.max(0,r.left)+Math.min(innerWidth,r.right))/2,y=(Math.max(0,r.top)+Math.min(innerHeight,r.bottom))/2;
    const hit=(el.getRootNode().elementFromPoint?.(x,y)||document.elementFromPoint(x,y));
    if(!hit||!(hit===el||el.contains(hit)))throw Error("Element obscured; observe again");
    return {...describe(el),x,y};
  };
  let pointerWatch=null;
  const api={
    pointerStart(id){if(pointerWatch)document.removeEventListener('mousemove',pointerWatch.listener,true);const el=node(id);const state={matched:false};state.listener=e=>{state.matched=e.composedPath().includes(el)||el.contains(e.target);};document.addEventListener('mousemove',state.listener,true);pointerWatch=state;return true;},
    pointerReady(){return !!pointerWatch?.matched;},
    pointerStop(){if(pointerWatch)document.removeEventListener('mousemove',pointerWatch.listener,true);pointerWatch=null;return true;},
    observe(args){
      const selector=args.selector||'a,button,input,textarea,select,[role],[tabindex],[contenteditable="true"],iframe';
      let all=elements(document,selector).filter(visible);
      if(args.query){const q=args.query.toLocaleLowerCase();all=all.filter(el=>name(el).toLocaleLowerCase().includes(q));}
      const text=(document.body?.innerText||"");
      return {title:document.title,url:location.href,text:text.slice(0,30000),elements:all.slice(0,500).map(describe),truncated:all.length>500||text.length>30000};
    },
    extract(args){const el=args.ref?node(args.ref):args.selector?document.querySelector(args.selector):document.body;if(!el)throw Error("Element not found");return (el.innerText||el.textContent||"").slice(0,100000);},
    point,
    focus(id){const el=node(id);point(id);el.focus();if(el.getRootNode().activeElement!==el)throw Error("Element cannot receive focus");return true;},
    fill(args){
      const el=node(args.ref);point(args.ref);if(el.readOnly)throw Error("Element readonly");el.focus();
      if(el instanceof HTMLInputElement||el instanceof HTMLTextAreaElement){if(el.type==="file")throw Error("Use upload for files");const proto=el instanceof HTMLTextAreaElement?HTMLTextAreaElement.prototype:HTMLInputElement.prototype;Object.getOwnPropertyDescriptor(proto,"value").set.call(el,args.text||"");}
      else if(el.isContentEditable){el.textContent=args.text||"";}else throw Error("Element is not editable");
      el.dispatchEvent(new Event("input",{bubbles:true,composed:true}));el.dispatchEvent(new Event("change",{bubbles:true}));return true;
    },
    select(args){const el=node(args.ref);point(args.ref);if(!(el instanceof HTMLSelectElement))throw Error("Element is not a select");const values=args.values||[];if(!el.multiple&&values.length!==1)throw Error("Single select requires one value");for(const v of values){if(!Array.from(el.options).some(o=>o.value===v&&!o.disabled))throw Error("Option unavailable: "+v);}for(const o of el.options)o.selected=values.includes(o.value);el.dispatchEvent(new Event("input",{bubbles:true}));el.dispatchEvent(new Event("change",{bubbles:true}));return true;},
    scroll(args){window.scrollBy({left:args.deltaX||0,top:args.deltaY||0,behavior:"instant"});return true;},
    file(id){const el=node(id);if(!(el instanceof HTMLInputElement)||el.type!=="file"||el.disabled)throw Error("Element is not an enabled file input");return el;}
  };
  Object.defineProperty(globalThis,"__pilot",{value:Object.freeze(api),configurable:false,writable:false});
  return true;
}
