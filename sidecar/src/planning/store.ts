// Versioned, atomic planning snapshot. The process shares one queue per root,
// including Agent-created store instances. Legacy JSON collections stay intact.
import { mkdir, readFile, rename, writeFile, rm, lstat } from "node:fs/promises";
import { pilotDataContainer, pilotHome } from "../home";
import { join, resolve } from "node:path";
import { randomBytes } from "node:crypto";
import type { CalendarEvent, PlanningGroup, PlanningReminder, PlanningTag, Todo, PlanningMutation } from "../protocol";
import { resourceChanged } from "../resource-events";

function rid(prefix: string) { return `${prefix}-${randomBytes(12).toString("hex")}`; }
interface PlanningData {
 schemaVersion: 1;
 todos: Todo[]; events: CalendarEvent[]; reminders: PlanningReminder[];
 groups: PlanningGroup[]; tags: PlanningTag[];
}
const keys = ["todos", "events", "reminders", "groups", "tags"] as const;
const queues = new Map<string, Promise<unknown>>();
function empty(): PlanningData { return {schemaVersion:1,todos:[],events:[],reminders:[],groups:[],tags:[]}; }
function text(value: unknown, label: string): asserts value is string { if (typeof value !== "string" || !value.trim()) throw new Error(`${label} is required`); }
function instant(value: unknown, label: string) { if (typeof value !== "number" || !Number.isFinite(value) || value <= 0) throw new Error(`${label} is invalid`); }
function todoValid(t: Omit<Todo,"id">) {
 text(t.title,"title"); if (!["open","completed"].includes(t.status)) throw new Error("invalid status");
 if (t.priority && !["low","medium","high"].includes(t.priority)) throw new Error("invalid priority");
 if (t.dueAt !== undefined) instant(t.dueAt,"dueAt");
}
function eventValid(e: Omit<CalendarEvent,"id">) {
 text(e.title,"title"); instant(e.startAt,"startAt");
 if (e.endAt !== undefined) { instant(e.endAt,"endAt"); if (e.endAt < e.startAt) throw new Error("endAt precedes startAt"); }
}

export class PlanningStore {
 readonly root: string;
 constructor(root?: string) { this.root = resolve(root ?? process.env.PILOT_PLANNING_ROOT ?? join(pilotHome(),pilotDataContainer(),"planning")); }
 private async read(name: string): Promise<string | undefined> {
  const path=join(this.root,name);
  try {
   if ((await lstat(this.root)).isSymbolicLink() || !(await lstat(this.root)).isDirectory()) throw new Error("unsafe planning directory");
   if (!(await lstat(path)).isFile()) throw new Error("unsafe planning file");
   return await readFile(path,"utf8");
  } catch(error) { if ((error as NodeJS.ErrnoException).code === "ENOENT") return undefined; throw error; }
 }
 private async load(): Promise<PlanningData> {
  const snapshot=await this.read("planning-v1.json");
  if (snapshot !== undefined) {
   const value=JSON.parse(snapshot);
   if (value.schemaVersion !== 1 || keys.some(k=>!Array.isArray(value[k]))) throw new Error("unsupported or corrupt planning snapshot");
   return value;
  }
  const value=empty();
  for (const key of keys) {
   const raw=await this.read(`${key}.json`); if (raw === undefined) continue;
   const collection=JSON.parse(raw);
   if (!Array.isArray(collection)) throw new Error(`corrupt planning collection: ${key}`);
   (value[key] as unknown[])=collection;
  }
  return value;
 }
 private async snapshot() { await queues.get(this.root); return this.load(); }
 private mutate<T>(operation: (data: PlanningData)=>T): Promise<T> {
  const pending=(queues.get(this.root) ?? Promise.resolve()).then(async()=>{
   const data=await this.load(); const result=operation(data);
   await mkdir(this.root,{recursive:true});
   const temporary=join(this.root,`.planning-${rid("tmp")}`);
   try {
    await writeFile(temporary,JSON.stringify(data,null,2),{encoding:"utf8",flag:"wx",mode:0o600});
    await rename(temporary,join(this.root,"planning-v1.json"));
   } finally { await rm(temporary,{force:true}); }
   resourceChanged("planning-changed");
   return structuredClone(result);
  });
  const tail=pending.catch(()=>{}); queues.set(this.root,tail);
  void tail.then(()=>{ if (queues.get(this.root)===tail) queues.delete(this.root); });
  return pending;
 }
 async listTodos(filter?: {status?:string;dueBefore?:number}) {
  return (await this.snapshot()).todos.filter(t=>(!filter?.status || t.status===filter.status) && (!filter?.dueBefore || !!t.dueAt && t.dueAt<filter.dueBefore));
 }
 createTodo(req: Omit<Todo,"id"|"status">): Promise<Todo> {
  const todo={...structuredClone(req),id:rid("todo"),status:"open" as const}; todoValid(todo);
  return this.mutate(d=>{ d.todos.push(todo); return todo; });
 }
 updateTodo(todo: Todo): Promise<Todo> {
  todo=structuredClone(todo); todoValid(todo);
  return this.mutate(d=>{const i=d.todos.findIndex(t=>t.id===todo.id);if(i<0)throw new Error(`unknown todo: ${todo.id}`);d.todos[i]=todo;return todo;});
 }
 completeTodo(id:string):Promise<void> {return this.mutate(d=>{const t=d.todos.find(t=>t.id===id);if(!t)throw new Error(`unknown todo: ${id}`);t.status="completed";});}
 async listEvents(range?: {startAt?:number;endAt?:number}) {
  return (await this.snapshot()).events.filter(e=>(!range?.startAt || (e.endAt ?? e.startAt)>=range.startAt) && (!range?.endAt || e.startAt<=range.endAt));
 }
 createEvent(req: Omit<CalendarEvent,"id">):Promise<CalendarEvent> {
  const event={...structuredClone(req),id:rid("ev")};eventValid(event);
  return this.mutate(d=>{d.events.push(event);return event;});
 }
 updateEvent(event:CalendarEvent):Promise<CalendarEvent> {
  event=structuredClone(event);eventValid(event);
  return this.mutate(d=>{const i=d.events.findIndex(e=>e.id===event.id);if(i<0)throw new Error(`unknown event: ${event.id}`);d.events[i]=event;return event;});
 }
 async listReminders(){return (await this.snapshot()).reminders;}
 createReminder(req:{targetType:"todo"|"calendar_event";targetId:string;triggerAt:number}):Promise<PlanningReminder> {
  instant(req.triggerAt,"triggerAt");
  const reminder={...structuredClone(req),id:rid("rem"),acked:false};
  return this.mutate(d=>{
   if (!["todo","calendar_event"].includes(req.targetType) || !(req.targetType==="todo"?d.todos:d.events).some(x=>x.id===req.targetId)) throw new Error("unknown reminder target");
   d.reminders.push(reminder);return reminder;
  });
 }
 ackReminder(id:string):Promise<void>{return this.mutate(d=>{const r=d.reminders.find(r=>r.id===id);if(!r)throw new Error(`unknown reminder: ${id}`);r.acked=true;});}
 async listGroups(){return (await this.snapshot()).groups;}
 createGroup(req:{name:string;scope:"todo"|"calendar"}):Promise<PlanningGroup>{
  text(req.name,"name");if(!["todo","calendar"].includes(req.scope))throw new Error("invalid group scope");
  const group={...req,id:rid("g")};return this.mutate(d=>{d.groups.push(group);return group;});
 }
 async listTags(){return (await this.snapshot()).tags;}
 createTag(req:{name:string}):Promise<PlanningTag>{text(req.name,"name");const tag={...req,id:rid("tag")};return this.mutate(d=>{d.tags.push(tag);return tag;});}
 change(req:PlanningMutation):Promise<void> {
  req=structuredClone(req);text(req.id,"id");
  return this.mutate(d=>{
   const key=({todo:"todos",event:"events",reminder:"reminders",group:"groups",tag:"tags"} as const)[req.entity];
   if(!key)throw new Error("invalid planning entity");
   const items=d[key]; const index=items.findIndex(x=>x.id===req.id);if(index<0)throw new Error(`unknown ${req.entity}: ${req.id}`);
   if(req.action==="delete") {
    items.splice(index,1);
    if(req.entity==="todo" || req.entity==="event")d.reminders=d.reminders.filter(r=>r.targetId!==req.id || r.targetType!==(req.entity==="todo"?"todo":"calendar_event"));
    if(req.entity==="group")for(const x of [...d.todos,...d.events])if(x.groupId===req.id)delete x.groupId;
    if(req.entity==="tag")for(const x of [...d.todos,...d.events])x.tagIds=x.tagIds?.filter(id=>id!==req.id);
   } else if(req.entity==="todo" && req.action==="restore")d.todos[index].status="open";
   else if((req.entity==="group" || req.entity==="tag") && req.action==="update"){text(req.name,"name");(items[index] as PlanningTag).name=req.name;}
   else if(req.entity==="reminder" && (req.action==="snooze" || req.action==="update")){instant(req.triggerAt,"triggerAt");const r=d.reminders[index];r.triggerAt=req.triggerAt!;r.acked=false;delete r.deliveredAt;}
   else if(req.entity==="reminder" && req.action==="delivered"){instant(req.triggerAt,"deliveredAt");d.reminders[index].deliveredAt=req.triggerAt;}
   else throw new Error("invalid planning operation");
  });
 }
}
