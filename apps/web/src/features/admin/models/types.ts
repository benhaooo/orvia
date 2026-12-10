/** 后端 `models.Protocol`。 */
export type Protocol = "openai" | "anthropic" | "google";

/** 美元 / 百万 token。 */
export interface Price {
  input: number;
  output: number;
  cacheRead: number;
  cacheWrite: number;
}

/** 后端 `models.ModelView`。 */
export interface ModelEntry {
  id: string;
  serviceId: string;
  name: string;
  model: string;
  vision: boolean;
  contextWindow: number | null;
  compactLimit: number | null;
  maxOutput: number | null;
  price: Price | null;
  isDefault: boolean;
  enabled: boolean;
  /** 引用这个模型的智能体数量。 */
  usedBy: number;
}

/** 后端 `models.ServiceView`。密钥从不下发，只有 `hasKey`。 */
export interface ModelService {
  id: string;
  name: string;
  /** 后端 `models.Provider*` 预设标识。 */
  provider: string;
  api: Protocol;
  baseUrl: string;
  hasKey: boolean;
  enabled: boolean;
  models: ModelEntry[];
}

export interface PresetModel {
  name: string;
  model: string;
  vision: boolean;
  contextWindow?: number;
  price?: Price;
}

export interface Preset {
  provider: string;
  name: string;
  api: Protocol;
  baseUrl: string;
  models: PresetModel[] | null;
}

export interface ModelCatalog {
  services: ModelService[];
  presets: Preset[];
}

export interface ServiceInput {
  name: string;
  provider: string;
  api: Protocol;
  baseUrl: string;
  /** 空字符串表示不修改已有密钥。 */
  apiKey: string;
  removeKey?: boolean;
  enabled?: boolean;
}

export interface ModelInput {
  name: string;
  model: string;
  vision: boolean;
  contextWindow: number | null;
  compactLimit: number | null;
  maxOutput: number | null;
  price: Price | null;
  enabled?: boolean;
}

export interface TestInput {
  serviceId?: string;
  provider: string;
  api: Protocol;
  baseUrl: string;
  apiKey: string;
  model: string;
}

export interface TestResult {
  ok: boolean;
  message: string;
  ms: number;
}
