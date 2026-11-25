({action,args,key}) => {
 if(innerWidth<=0||innerHeight<=0)throw Error('Call browser_present to display this native tab before interacting with it');
 const name=el=>(el.getAttribute('aria-label')||(el.getAttribute('aria-labelledby')||'').split(/\s+/).map(id=>document.getElementById(id)?.textContent||'').join(' ').trim()||Array.from(el.labels||[]).map(x=>x.textContent).join(' ')||el.innerText||el.getAttribute('placeholder')||el.getAttribute('title')||'').trim().slice(0,300);
 const visible=el=>{const r=el.getBoundingClientRect(),s=getComputedStyle(el);return r.width>0&&r.height>0&&s.visibility!=='hidden'&&s.display!=='none';};
 let state=globalThis[key];
 if(!state){state={refs:new Map(),ids:new WeakMap(),next:0};Object.defineProperty(globalThis,key,{value:state,configurable:true});}
 const ref=el=>{let id=state.ids.get(el);if(!id){id=key+':'+(++state.next);state.ids.set(el,id);state.refs.set(id,el);}return id;};
 const node=id=>{const el=state.refs.get(id);if(!el?.isConnected)throw Error('Stale element reference; observe again');return el;};
 const interact=el=>{if(el.disabled||el.getAttribute('aria-disabled')==='true')throw Error('Element disabled');el.scrollIntoView({block:'center',inline:'center'});if(!visible(el))throw Error('Element not visible');const r=el.getBoundingClientRect();const hit=el.getRootNode().elementFromPoint((Math.max(0,r.left)+Math.min(innerWidth,r.right))/2,(Math.max(0,r.top)+Math.min(innerHeight,r.bottom))/2);if(!hit||!(el===hit||el.contains(hit)))throw Error('Element obscured');};
 const collect=(root,selector)=>{const out=Array.from(root.querySelectorAll(selector));for(const el of root.querySelectorAll('*'))if(el.shadowRoot)out.push(...collect(el.shadowRoot,selector));return out;};
 if(['observe','find','wait'].includes(action)){
  let all=collect(document,args.selector||'a,button,input,textarea,select,[role],[tabindex],[contenteditable="true"],iframe').filter(visible);
  if(args.query)all=all.filter(el=>name(el).toLowerCase().includes(args.query.toLowerCase()));
  const text=document.body?.innerText||'';
  return {title:document.title,url:location.href,text:text.slice(0,30000),truncated:all.length>500||text.length>30000,elements:all.slice(0,500).map(el=>{const r=el.getBoundingClientRect();return {ref:ref(el),name:name(el),role:el.getAttribute('role')||({A:'link',BUTTON:'button',INPUT:'textbox',TEXTAREA:'textbox',SELECT:'combobox'}[el.tagName]||el.tagName.toLowerCase()),tag:el.tagName.toLowerCase(),disabled:!!el.disabled,x:r.x,y:r.y,width:r.width,height:r.height};})};
 }
 if(action==='extract'){const el=args.ref?node(args.ref):args.selector?document.querySelector(args.selector):document.body;if(!el)throw Error('Element not found');return (el.innerText||el.textContent||'').slice(0,100000);}
 if(action==='scroll'){const x=args.deltaX||0,y=args.deltaY||0;if(!Number.isFinite(x)||!Number.isFinite(y)||Math.abs(x)>100000||Math.abs(y)>100000)throw Error('Invalid scroll delta');(args.ref?node(args.ref):window).scrollBy(x,y);return true;}
 const el=node(args.ref);interact(el);
 if(action==='click'){if(args.button&&args.button!=='left'||args.clickCount>1)throw Error('Only a single DOM click is supported');el.click();return true;}
 if(action==='fill'){
  if(el.readOnly)throw Error('Element readonly');el.focus();
  if(el instanceof HTMLInputElement||el instanceof HTMLTextAreaElement){if(el.type==='file')throw Error('Choose files manually in this container');const proto=el instanceof HTMLTextAreaElement?HTMLTextAreaElement.prototype:HTMLInputElement.prototype;Object.getOwnPropertyDescriptor(proto,'value').set.call(el,args.text||'');}
  else if(el.isContentEditable)el.textContent=args.text||'';else throw Error('Element is not editable');
 } else if(action==='select'){
  if(!(el instanceof HTMLSelectElement))throw Error('Element is not a select');const values=args.values||[];
  if(!el.multiple&&values.length!==1)throw Error('Single select requires one value');for(const v of values)if(!Array.from(el.options).some(o=>o.value===v&&!o.disabled))throw Error('Option unavailable');for(const o of el.options)o.selected=values.includes(o.value);
 } else throw Error('Unsupported operation');
 el.dispatchEvent(new Event('input',{bubbles:true,composed:true}));el.dispatchEvent(new Event('change',{bubbles:true}));return true;
}
