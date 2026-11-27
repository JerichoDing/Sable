import { join } from "node:path";
import { sableAgentDir } from "./home";

// Model configuration and credentials share the agent directory selected at startup.
const agentDir = sableAgentDir();
export const modelsConfigPath = join(agentDir, "models.json");
export const modelAuthPath = join(agentDir, "auth.json");
