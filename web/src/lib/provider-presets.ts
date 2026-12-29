export interface PresetURLOption {
  id: string;
  label: string;
  baseUrl: string;
}

export interface ProviderPreset {
  id: string;
  label: string;
  baseUrl: string;
  wireType: 'openai_compat' | 'anthropic_compat';
  urlOptions?: PresetURLOption[];
}

const DASHSCOPE_PAYG = 'https://dashscope.aliyuncs.com/compatible-mode/v1';
const DASHSCOPE_CODING = 'https://coding.dashscope.aliyuncs.com/v1';
const DASHSCOPE_CODING_INTL = 'https://coding-intl.dashscope.aliyuncs.com/v1';
const DASHSCOPE_TOKEN_PLAN = 'https://token-plan.cn-beijing.maas.aliyuncs.com/compatible-mode/v1';

/** 云大厂：阿里云百炼 */
const bailianOptions: PresetURLOption[] = [
  { id: 'payg', label: '按量 / Credits', baseUrl: DASHSCOPE_PAYG },
  { id: 'coding_plan', label: 'Coding Plan', baseUrl: DASHSCOPE_CODING },
  { id: 'coding_plan_intl', label: 'Coding Plan（国际）', baseUrl: DASHSCOPE_CODING_INTL },
  { id: 'token_plan', label: 'Token Plan（团队版）', baseUrl: DASHSCOPE_TOKEN_PLAN },
];

/** 云大厂：腾讯云 */
const tencentOptions: PresetURLOption[] = [
  { id: 'hunyuan', label: '混元（按量 / Credits）', baseUrl: 'https://api.hunyuan.cloud.tencent.com/v1' },
  { id: 'tokenhub', label: 'TokenHub（聚合 Tokens）', baseUrl: 'https://tokenhub.tencentmaas.com/v1' },
  { id: 'token_plan', label: 'Token Plan', baseUrl: 'https://api.lkeap.cloud.tencent.com/plan/v3' },
];

/** 云大厂：华为云 */
const huaweiOptions: PresetURLOption[] = [
  { id: 'maas_openai', label: 'MaaS OpenAI 兼容（国内）', baseUrl: 'https://api.modelarts-maas.com/openai/v1' },
  { id: 'maas_v1', label: 'MaaS 标准 V1', baseUrl: 'https://api.modelarts-maas.com/v1' },
  { id: 'hk_openai', label: 'MaaS OpenAI 兼容（香港）', baseUrl: 'https://api-ap-southeast-1.modelarts-maas.com/openai/v1' },
];

/** 云大厂：字节方舟 */
const volcengineOptions: PresetURLOption[] = [
  { id: 'payg', label: '按量 / Tokens', baseUrl: 'https://ark.cn-beijing.volces.com/api/v3' },
  { id: 'coding_plan', label: 'Coding Plan', baseUrl: 'https://ark.cn-beijing.volces.com/api/coding/v3' },
];

/** 云大厂：百度千帆 */
const qianfanOptions: PresetURLOption[] = [
  { id: 'payg', label: '按量（MaaS V2）', baseUrl: 'https://qianfan.baidubce.com/v2' },
  { id: 'coding_plan', label: 'Coding Plan', baseUrl: 'https://qianfan.baidubce.com/v2/coding' },
];

/** 模型原厂：MiniMax */
const minimaxOptions: PresetURLOption[] = [
  { id: 'global', label: '全球（按量 / Token Plan）', baseUrl: 'https://api.minimax.io/v1' },
  { id: 'mainland', label: '国内（按量 / Token Plan）', baseUrl: 'https://api.minimaxi.com/v1' },
];

/** 模型原厂：智谱 */
const zhipuOptions: PresetURLOption[] = [
  { id: 'payg', label: '按量 / Credits', baseUrl: 'https://open.bigmodel.cn/api/paas/v4/' },
  { id: 'coding_plan', label: 'Coding Plan', baseUrl: 'https://open.bigmodel.cn/api/coding/paas/v4' },
];

/** 模型原厂：小米 MiMo */
const mimoOptions: PresetURLOption[] = [
  { id: 'payg', label: '按量付费', baseUrl: 'https://api.xiaomimimo.com/v1' },
  { id: 'token_plan_cn', label: 'Token Plan（中国）', baseUrl: 'https://token-plan-cn.xiaomimimo.com/v1' },
  { id: 'token_plan_sgp', label: 'Token Plan（新加坡）', baseUrl: 'https://token-plan-sgp.xiaomimimo.com/v1' },
  { id: 'token_plan_ams', label: 'Token Plan（欧洲）', baseUrl: 'https://token-plan-ams.xiaomimimo.com/v1' },
];

/** 模型原厂：阶跃星辰 */
const stepfunOptions: PresetURLOption[] = [
  { id: 'default', label: 'OpenAI 兼容', baseUrl: 'https://api.stepfun.com/v1' },
];

/** 模型原厂：月之暗面 Kimi */
const moonshotOptions: PresetURLOption[] = [
  { id: 'cn', label: '国内', baseUrl: 'https://api.moonshot.cn/v1' },
  { id: 'intl', label: '国际', baseUrl: 'https://api.moonshot.ai/v1' },
];

/** 模型原厂：百川智能 */
const baichuanOptions: PresetURLOption[] = [
  { id: 'default', label: 'OpenAI 兼容', baseUrl: 'https://api.baichuan-ai.com/v1' },
];

/** 模型原厂：Agnes AI（新加坡全模态，文本 / 图像 / 视频） */
const agnesOptions: PresetURLOption[] = [
  { id: 'default', label: 'OpenAI 兼容', baseUrl: 'https://api.agnes-ai.cn/v1' },
];

/** 多模态原厂：商汤 SenseNova */
const sensenovaOptions: PresetURLOption[] = [
  { id: 'openai', label: 'OpenAI 兼容（积分）', baseUrl: 'https://token.sensenova.cn/v1' },
];

/** 多模态原厂：讯飞星辰 */
const iflytekOptions: PresetURLOption[] = [
  { id: 'payg', label: '按量 / 积分', baseUrl: 'https://maas-api.cn-huabei-1.xf-yun.com/v2' },
  { id: 'token_plan', label: 'Token Plan', baseUrl: 'https://maas-token-api.cn-huabei-1.xf-yun.com/v2' },
  { id: 'coding_plan', label: 'Coding Plan', baseUrl: 'https://maas-coding-api.cn-huabei-1.xf-yun.com/v2' },
];

/** 运营商：天翼云 */
const ctyunOptions: PresetURLOption[] = [
  { id: 'wishub_x1', label: '星辰 MaaS（wishub-x1）', baseUrl: 'https://wishub-x1.ctyun.cn/v1' },
  { id: 'tokenhub_x6', label: 'TokenHub（wishub-x6）', baseUrl: 'https://wishub-x6.ctyun.cn/v1' },
];

/** 运营商：中国移动 */
const chinamobileOptions: PresetURLOption[] = [
  { id: 'moma', label: 'MoMA / 九天（Tokens）', baseUrl: 'https://jiutian.10086.cn/largemodel/moma/api/v3' },
];

/** 运营商：中国联通 */
const unicomOptions: PresetURLOption[] = [
  { id: 'yuanjing', label: '元景 MaaS（Tokens）', baseUrl: 'https://maas.ai-yuanjing.com/openapi/compatible-mode/v1' },
];

/** 基础软件：九章云极 */
const datacanvasOptions: PresetURLOption[] = [
  { id: 'coding_plan', label: 'Coding Plan（Credits）', baseUrl: 'https://codingplan.alayanew.com/v1' },
];

/** 模型聚合 / 推理服务：硅基流动 */
const siliconflowOptions: PresetURLOption[] = [
  { id: 'cn', label: '国内', baseUrl: 'https://api.siliconflow.cn/v1' },
  { id: 'intl', label: '国际', baseUrl: 'https://api.siliconflow.com/v1' },
];

/** 模型聚合 / 推理服务：Groq */
const groqOptions: PresetURLOption[] = [
  { id: 'default', label: 'OpenAI 兼容', baseUrl: 'https://api.groq.com/openai/v1' },
];

/** 模型聚合 / 推理服务：Together AI */
const togetherOptions: PresetURLOption[] = [
  { id: 'default', label: 'OpenAI 兼容', baseUrl: 'https://api.together.xyz/v1' },
];

/** 模型聚合 / 推理服务：Fireworks AI */
const fireworksOptions: PresetURLOption[] = [
  { id: 'default', label: 'OpenAI 兼容', baseUrl: 'https://api.fireworks.ai/inference/v1' },
];

/** 模型聚合 / 推理服务：DeepInfra */
const deepinfraOptions: PresetURLOption[] = [
  { id: 'default', label: 'OpenAI 兼容', baseUrl: 'https://api.deepinfra.com/v1/openai' },
];

/** 模型聚合 / 推理服务：Cerebras */
const cerebrasOptions: PresetURLOption[] = [
  { id: 'default', label: 'OpenAI 兼容', baseUrl: 'https://api.cerebras.ai/v1' },
];

/** 模型聚合 / 推理服务：PPIO 派欧云 */
const ppioOptions: PresetURLOption[] = [
  { id: 'default', label: 'OpenAI 兼容', baseUrl: 'https://api.ppinfra.com/v3/openai' },
];

/** 模型聚合 / 推理服务：七牛云 Token Plan */
const qiniuOptions: PresetURLOption[] = [
  { id: 'default', label: 'OpenAI 兼容', baseUrl: 'https://api.qiniu.com/ai/v1' },
];

/** 模型原厂：美团 LongCat */
const longcatOptions: PresetURLOption[] = [
  { id: 'default', label: 'OpenAI 兼容', baseUrl: 'https://api.longcat.chat/openai/v1' },
];

/** 面壁智能 MiniCPM */
const modelbestOptions: PresetURLOption[] = [
  { id: 'default', label: 'OpenAI 兼容', baseUrl: 'https://api.modelbest.cn/v1' },
];

/** 蚂蚁百灵 InclusionAI */
const antlingOptions: PresetURLOption[] = [
  { id: 'default', label: 'OpenAI 兼容', baseUrl: 'https://api.ant-ling.com/v1' },
];

/** 360 智脑 */
const ai360Options: PresetURLOption[] = [
  { id: 'default', label: 'OpenAI 兼容', baseUrl: 'https://api.360.cn/v1' },
];

/** 国家超算中心 */
const scnetOptions: PresetURLOption[] = [
  { id: 'default', label: 'OpenAI 兼容', baseUrl: 'https://api.scnet.cn/api/llm/v1' },
];

/** 海外模型原厂：Google Gemini（OpenAI 兼容层） */
const geminiOptions: PresetURLOption[] = [
  { id: 'default', label: 'OpenAI 兼容', baseUrl: 'https://generativelanguage.googleapis.com/v1beta/openai' },
];

/** 海外模型原厂：xAI Grok */
const xaiOptions: PresetURLOption[] = [
  { id: 'default', label: 'OpenAI 兼容', baseUrl: 'https://api.x.ai/v1' },
];

/** 海外模型原厂：Mistral AI */
const mistralOptions: PresetURLOption[] = [
  { id: 'default', label: 'OpenAI 兼容', baseUrl: 'https://api.mistral.ai/v1' },
];

/** 海外模型原厂：Perplexity */
const perplexityOptions: PresetURLOption[] = [
  { id: 'default', label: 'OpenAI 兼容', baseUrl: 'https://api.perplexity.ai' },
];

/** 海外模型原厂：Cohere（OpenAI 兼容层） */
const cohereOptions: PresetURLOption[] = [
  { id: 'default', label: 'OpenAI 兼容', baseUrl: 'https://api.cohere.ai/compatibility/v1' },
];

/** 海外推理服务：NVIDIA */
const nvidiaOptions: PresetURLOption[] = [
  { id: 'default', label: 'OpenAI 兼容', baseUrl: 'https://integrate.api.nvidia.com/v1' },
];

export const PROVIDER_PRESETS: ProviderPreset[] = [
  { id: 'bailian', label: '阿里云百炼', baseUrl: DASHSCOPE_PAYG, wireType: 'openai_compat', urlOptions: bailianOptions },
  { id: 'tencent', label: '腾讯云', baseUrl: tencentOptions[0].baseUrl, wireType: 'openai_compat', urlOptions: tencentOptions },
  { id: 'huawei', label: '华为云', baseUrl: huaweiOptions[0].baseUrl, wireType: 'openai_compat', urlOptions: huaweiOptions },
  { id: 'volcengine', label: '字节方舟', baseUrl: volcengineOptions[0].baseUrl, wireType: 'openai_compat', urlOptions: volcengineOptions },
  { id: 'qianfan', label: '百度千帆', baseUrl: qianfanOptions[0].baseUrl, wireType: 'openai_compat', urlOptions: qianfanOptions },
  { id: 'minimax', label: 'MiniMax', baseUrl: minimaxOptions[0].baseUrl, wireType: 'openai_compat', urlOptions: minimaxOptions },
  { id: 'zhipu', label: '智谱', baseUrl: zhipuOptions[0].baseUrl, wireType: 'openai_compat', urlOptions: zhipuOptions },
  { id: 'mimo', label: '小米 MiMo', baseUrl: mimoOptions[0].baseUrl, wireType: 'openai_compat', urlOptions: mimoOptions },
  { id: 'stepfun', label: '阶跃星辰', baseUrl: stepfunOptions[0].baseUrl, wireType: 'openai_compat', urlOptions: stepfunOptions },
  {
    id: 'deepseek',
    label: 'DeepSeek',
    baseUrl: 'https://api.deepseek.com',
    wireType: 'openai_compat',
    urlOptions: [{ id: 'openai', label: 'OpenAI 兼容', baseUrl: 'https://api.deepseek.com' }],
  },
  { id: 'moonshot', label: '月之暗面 Kimi', baseUrl: moonshotOptions[0].baseUrl, wireType: 'openai_compat', urlOptions: moonshotOptions },
  { id: 'baichuan', label: '百川智能', baseUrl: baichuanOptions[0].baseUrl, wireType: 'openai_compat', urlOptions: baichuanOptions },
  { id: 'agnes', label: 'Agnes AI', baseUrl: agnesOptions[0].baseUrl, wireType: 'openai_compat', urlOptions: agnesOptions },
  { id: 'sensenova', label: '商汤 SenseNova', baseUrl: sensenovaOptions[0].baseUrl, wireType: 'openai_compat', urlOptions: sensenovaOptions },
  { id: 'iflytek', label: '讯飞星辰', baseUrl: iflytekOptions[0].baseUrl, wireType: 'openai_compat', urlOptions: iflytekOptions },
  { id: 'ctyun', label: '天翼云', baseUrl: ctyunOptions[0].baseUrl, wireType: 'openai_compat', urlOptions: ctyunOptions },
  { id: 'chinamobile', label: '中国移动', baseUrl: chinamobileOptions[0].baseUrl, wireType: 'openai_compat', urlOptions: chinamobileOptions },
  { id: 'unicom', label: '中国联通', baseUrl: unicomOptions[0].baseUrl, wireType: 'openai_compat', urlOptions: unicomOptions },
  { id: 'datacanvas', label: '九章云极', baseUrl: datacanvasOptions[0].baseUrl, wireType: 'openai_compat', urlOptions: datacanvasOptions },
  { id: 'siliconflow', label: '硅基流动', baseUrl: siliconflowOptions[0].baseUrl, wireType: 'openai_compat', urlOptions: siliconflowOptions },
  { id: 'groq', label: 'Groq', baseUrl: groqOptions[0].baseUrl, wireType: 'openai_compat', urlOptions: groqOptions },
  { id: 'together', label: 'Together AI', baseUrl: togetherOptions[0].baseUrl, wireType: 'openai_compat', urlOptions: togetherOptions },
  { id: 'fireworks', label: 'Fireworks AI', baseUrl: fireworksOptions[0].baseUrl, wireType: 'openai_compat', urlOptions: fireworksOptions },
  { id: 'deepinfra', label: 'DeepInfra', baseUrl: deepinfraOptions[0].baseUrl, wireType: 'openai_compat', urlOptions: deepinfraOptions },
  { id: 'cerebras', label: 'Cerebras', baseUrl: cerebrasOptions[0].baseUrl, wireType: 'openai_compat', urlOptions: cerebrasOptions },
  { id: 'ppio', label: 'PPIO 派欧云', baseUrl: ppioOptions[0].baseUrl, wireType: 'openai_compat', urlOptions: ppioOptions },
  { id: 'qiniu', label: '七牛云 Token Plan', baseUrl: qiniuOptions[0].baseUrl, wireType: 'openai_compat', urlOptions: qiniuOptions },
  { id: 'longcat', label: '美团 LongCat', baseUrl: longcatOptions[0].baseUrl, wireType: 'openai_compat', urlOptions: longcatOptions },
  { id: 'modelbest', label: '面壁智能 MiniCPM', baseUrl: modelbestOptions[0].baseUrl, wireType: 'openai_compat', urlOptions: modelbestOptions },
  { id: 'antling', label: '蚂蚁百灵 InclusionAI', baseUrl: antlingOptions[0].baseUrl, wireType: 'openai_compat', urlOptions: antlingOptions },
  { id: 'ai360', label: '360 智脑', baseUrl: ai360Options[0].baseUrl, wireType: 'openai_compat', urlOptions: ai360Options },
  { id: 'scnet', label: '国家超算中心', baseUrl: scnetOptions[0].baseUrl, wireType: 'openai_compat', urlOptions: scnetOptions },
  { id: 'gemini', label: 'Google Gemini', baseUrl: geminiOptions[0].baseUrl, wireType: 'openai_compat', urlOptions: geminiOptions },
  { id: 'xai', label: 'xAI Grok', baseUrl: xaiOptions[0].baseUrl, wireType: 'openai_compat', urlOptions: xaiOptions },
  { id: 'mistral', label: 'Mistral AI', baseUrl: mistralOptions[0].baseUrl, wireType: 'openai_compat', urlOptions: mistralOptions },
  { id: 'perplexity', label: 'Perplexity', baseUrl: perplexityOptions[0].baseUrl, wireType: 'openai_compat', urlOptions: perplexityOptions },
  { id: 'cohere', label: 'Cohere', baseUrl: cohereOptions[0].baseUrl, wireType: 'openai_compat', urlOptions: cohereOptions },
  { id: 'nvidia', label: 'NVIDIA', baseUrl: nvidiaOptions[0].baseUrl, wireType: 'openai_compat', urlOptions: nvidiaOptions },
  // OpenCode：同商双端点——按量付费（Console）与 Go 订阅（要求 x-opencode-session 会话头）
  { id: 'opencode', label: 'OpenCode', baseUrl: 'https://opencode.ai/inference/openai/v1', wireType: 'openai_compat' },
  { id: 'opencodego', label: 'OpenCode Go', baseUrl: 'https://opencode.ai/inference/go/openai/v1', wireType: 'openai_compat' },
  // 本地推理：llama.cpp（llama-server），默认端口 8080，可按实际部署修改 Base URL
  { id: 'llamacpp', label: 'llama.cpp（本地）', baseUrl: 'http://localhost:8080/v1', wireType: 'openai_compat' },
];

export const CUSTOM_WIRE_TYPE = 'openai_compat';

/** 旧版预设，仅用于编辑已保存配置，不出现在添加列表 */
const LEGACY_PRESETS: ProviderPreset[] = [
  {
    id: 'qwen',
    label: '通义千问',
    baseUrl: DASHSCOPE_PAYG,
    wireType: 'openai_compat',
    urlOptions: bailianOptions,
  },
  {
    id: 'anthropic',
    label: 'Anthropic',
    baseUrl: 'https://api.anthropic.com',
    wireType: 'anthropic_compat',
    urlOptions: [{ id: 'official', label: '官方 API', baseUrl: 'https://api.anthropic.com' }],
  },
];

export function isPresetType(t: string): boolean {
  return !!presetById(t);
}

export function presetById(id: string): ProviderPreset | undefined {
  return PROVIDER_PRESETS.find((p) => p.id === id)
    ?? LEGACY_PRESETS.find((p) => p.id === id);
}

export function endpointIdForBaseUrl(preset: ProviderPreset, baseUrl: string): string {
  const opts = presetUrlOptions(preset);
  const exact = opts.find((o) => o.baseUrl === baseUrl.trim());
  return exact?.id ?? opts[0]?.id ?? 'default';
}

export function presetUrlOptions(preset: ProviderPreset): PresetURLOption[] {
  if (preset.urlOptions?.length) return preset.urlOptions;
  return [{ id: 'default', label: '默认', baseUrl: preset.baseUrl }];
}

export type ReasoningUI = 'toggle' | 'effort';

export function reasoningUI(providerType?: string): ReasoningUI | null {
  if (!providerType) return null;
  switch (providerType) {
    case 'qwen':
    case 'bailian':
    case 'minimax':
    case 'anthropic':
    case 'anthropic_compat':
      return 'toggle';
    case 'mimo':
    case 'llamacpp':
    case 'volcengine':
    case 'qianfan':
    case 'zhipu':
    case 'openai_compat':
      return 'effort';
    default:
      return 'effort';
  }
}

export type ReasoningMode = 'none' | 'low' | 'medium' | 'high';

export const DEFAULT_REASONING_MODE: ReasoningMode = 'medium';
