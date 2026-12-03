import { httpGet, httpPut } from './request';

export type TelemetryLogLevel = 'debug' | 'info' | 'warn' | 'error';

export interface TelemetryConfigView {
  version: number;
  endpoint: string;
  service_name: string;
  stream_name: string;
  logs_enabled: boolean;
  logs_level: TelemetryLogLevel;
  metrics_enabled: boolean;
  insecure_skip_verify: boolean;
  has_authorization: boolean;
}

export interface TelemetryUpdateInput {
  version: number;
  endpoint: string;
  service_name: string;
  stream_name: string;
  logs_enabled: boolean;
  logs_level: TelemetryLogLevel;
  metrics_enabled: boolean;
  insecure_skip_verify: boolean;
  authorization?: string;
  clear_authorization?: boolean;
}

export const getTelemetryConfig = () => httpGet<TelemetryConfigView>('/telemetry/config');

export const saveTelemetryConfig = (input: TelemetryUpdateInput) =>
  httpPut<TelemetryConfigView>('/telemetry/config', input);
