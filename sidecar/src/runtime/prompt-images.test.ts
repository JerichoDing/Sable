import { expect, test } from "bun:test";
import { validatePromptImages } from "./prompt-images";
import { sessionRoutes } from "../rpc/sessions";
import { fakeSession, makeCtx } from "../rpc/testing";
import type { PromptImage } from "../protocol";

const image: PromptImage = { name: "pixel.png", mimeType: "image/png", data: "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+aD1sAAAAASUVORK5CYII=" };

test("RPC forwards typed images and rejects malformed payloads before calling a session", async () => {
 const {ctx} = makeCtx();
 let received: PromptImage[] | undefined; let calls = 0;
 ctx.sessions.set("images", fakeSession("images", {prompt: async (_text, images) => { received = images; calls++; }}));
 const prompt = sessionRoutes.prompt!;
 await prompt({sessionId:"images", text:"look",images:[image]},ctx);
 expect(received).toEqual([image]);
 await expect(prompt({sessionId:"images",text:"bad",images:[{...image,data:"%%%="}]},ctx)).rejects.toThrow();
 expect(calls).toBe(1);
});

test("image count, MIME and decoded size limits",()=>{
 expect(()=>validatePromptImages(undefined)).not.toThrow();
 expect(()=>validatePromptImages([image])).not.toThrow();
 expect(()=>validatePromptImages(Array(9).fill(image))).toThrow();
 expect(()=>validatePromptImages([{...image,mimeType:"application/pdf"}])).toThrow();
 expect(()=>validatePromptImages([{...image,data:Buffer.alloc(5*1024*1024+1).toString("base64")}])).toThrow();
 expect(()=>validatePromptImages(Array(5).fill({...image,data:Buffer.alloc(5*1024*1024).toString("base64")}))).toThrow();
});
