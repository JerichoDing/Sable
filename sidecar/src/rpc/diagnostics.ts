import type { TelemetryDiagnosticsRequest, TelemetryDiagnosticsResponse } from "../protocol";
import { appTelemetry, buildTelemetryDiagnostics } from "../runtime/telemetry";
import type { RpcHandler } from "./index";

export const diagnosticsRoutes: Record<string, RpcHandler> = {
  async telemetryDiagnostics(params): Promise<TelemetryDiagnosticsResponse> {
    const req = (params ?? {}) as TelemetryDiagnosticsRequest;
    if (req.limit !== undefined && (!Number.isFinite(req.limit) || req.limit < 1)) {
      throw new Error("invalid telemetry limit");
    }
    return buildTelemetryDiagnostics(appTelemetry, { limit: req.limit });
  },
};
