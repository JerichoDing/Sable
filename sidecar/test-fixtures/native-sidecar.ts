// Cross-language test process. Not imported by production main/build.
import { startSidecar } from "../src/main";
import { fakeSession } from "../src/rpc/testing";
import { PROTOCOL_VERSION } from "../src/protocol";
const token=process.env.MYGO_PI_AUTH_TOKEN!;delete process.env.MYGO_PI_AUTH_TOKEN;
const server=await startSidecar(async(req,emit,services)=>({session:fakeSession(req.sessionId!,{
  prompt:async text=>{
    const result=await services!.native!.call("browser","observe",{text});
    emit({type:"message-delta",sessionId:req.sessionId!,text:JSON.stringify(result)});
  },
})}),token);
console.log(JSON.stringify({event:"ready",port:server.port,protocolVersion:PROTOCOL_VERSION}));
const stop=async()=>{await server.shutdown();process.exit(0)};
process.on("SIGTERM",stop);process.on("SIGINT",stop);
