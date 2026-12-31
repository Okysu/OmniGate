// Built-in vendor icons (src/assets/vendors). The vendor an administrator entered decides;
// an empty or unknown one falls back to the model name.

const FILES = import.meta.glob<string>('../assets/vendors/*.svg', { eager: true, query: '?no-inline', import: 'default' })

export interface VendorIcon {
  id: string
  url: string
  /** Single-colour logo: painted in the text colour, so it works in both themes. */
  mono: boolean
}

const MONO = new Set(['ai21', 'baai', 'elevenlabs', 'fishaudio', 'flux', 'ibm', 'ideogram', 'jina', 'longcat', 'midjourney', 'moonshot', 'openai', 'recraft', 'runway', 'suno', 'voyage', 'xai', 'xiaomi', 'yi'])

/** `[icon, vendor names, model names]`, tested in order against lower-cased text. */
const RULES: [id: string, vendor: RegExp, model: RegExp | null][] = [
  // Names containing another vendor's name come first.
  ['volcengine', /volc|火山/, null],
  ['huawei', /huawei|华为|盘古/, /\bpangu\b/],
  ['openai', /open\s?ai/, /\b(?:gpt|chatgpt|codex|dall-?e|whisper|sora|davinci|babbage|o[1-9])(?![a-z])|text-embedding-(?:3|ada)|\b(?:tts-1|omni-moderation)/],
  ['anthropic', /anthropic|claude/, /\bclaude/],
  ['google', /google|gemini|deepmind|谷歌/, /\b(?:gemini|gemma|imagen|veo|palm|learnlm|nano-?banana)/],
  ['deepseek', /deep\s?seek|深度求索/, /\bdeepseek/],
  ['qwen', /qwen|tongyi|alibaba|aliyun|bailian|dashscope|阿里|通义|千问|百炼/, /\b(?:qwen|qwq|qvq|wanx?\d|tongyi)|\bgte-/],
  ['moonshot', /moonshot|kimi|月之暗面/, /\b(?:kimi|moonshot)/],
  ['zhipu', /zhipu|bigmodel|\bz\.?ai\b|智谱|智普/, /\b(?:chat)?glm|\bcog(?:view|video)/],
  ['minimax', /minimax|hailuo|稀宇|海螺/, /\b(?:minimax|abab|hailuo)/],
  ['doubao', /byte\s?dance|doubao|字节|豆包/, /\b(?:doubao|seed(?:ream|ance|-oss|-\d)|skylark)/],
  ['hunyuan', /tencent|hunyuan|腾讯|混元/, /\b(?:hunyuan|hy\d)/],
  ['baidu', /baidu|wenxin|qianfan|百度|文心|千帆/, /\bernie/],
  ['xai', /\bx\.?ai\b|grok/, /\bgrok/],
  ['mistral', /mistral/, /\b(?:mi[sx]tral|codestral|devstral|ministral|magistral|pixtral|voxtral)/],
  ['cohere', /cohere/, /\b(?:command-(?:r|a|light)|c4ai|aya-|rerank-(?:v\d|english|multilingual))|embed-(?:v\d|english|multilingual)/],
  ['nvidia', /nvidia|英伟达/, /\bnemotron|\bnvidia/],
  ['microsoft', /microsoft|azure|微软/, /\b(?:phi-\d|mai-)/],
  ['xiaomi', /xiaomi|mimo|小米/, /\bmimo/],
  ['stepfun', /stepfun|阶跃/, /\bstep-/],
  ['yi', /01\.?ai|lingyi|零一/, /\byi-/],
  ['baichuan', /baichuan|百川/, /\bbaichuan/],
  ['spark', /iflytek|xfyun|spark|讯飞|星火/, /\bspark/],
  ['internlm', /internlm|书生|上海人工智能/, /\bintern(?:lm|vl|-?s\d)/],
  ['perplexity', /perplexity/, /\bsonar/],
  ['jina', /jina/, /\bjina/],
  ['baai', /baai|智源/, /\bbge-/],
  ['voyage', /voyage/, /\bvoyage/],
  ['stability', /stability/, /\b(?:stable-|sdxl|sd3)/],
  ['flux', /black\s?forest|\bbfl\b|flux/, /\bflux/],
  ['midjourney', /midjourney/, /\b(?:midjourney|mj[-_])/],
  ['suno', /suno/, /\b(?:suno|chirp)/],
  ['kling', /kling|kuaishou|可灵|快手/, /\bkling/],
  ['kwaipilot', /kwai/, /\b(?:kat-|kwaipilot)/],
  ['vidu', /vidu|生数/, /\bvidu/],
  ['longcat', /longcat|meituan|美团/, /\blongcat/],
  ['amazon', /amazon|\baws\b|亚马逊/, /\bnova-(?:micro|lite|pro|premier|canvas|reel|sonic)|\btitan-/],
  ['ling', /\bant\b|inclusion|\bling\b|蚂蚁|百灵/, /\b(?:ling|ring|ming)-/],
  ['runway', /runway/, /\b(?:runway|gen-?[34]\b)/],
  ['luma', /luma/, /\b(?:luma|ray-\d)/],
  ['elevenlabs', /eleven/, /\beleven/],
  ['fishaudio', /fish/, /\bfish-/],
  ['ideogram', /ideogram/, /\bideogram/],
  ['recraft', /recraft/, /\brecraft/],
  ['sensenova', /sense(?:nova|time)|商汤|日日新/, /\bsense/],
  ['skywork', /skywork|kunlun|昆仑|天工/, /\bskywork/],
  ['ai21', /ai21/, /\bjamba/],
  ['ibm', /\bibm\b/, /\bgranite/],
  // Last: other vendors' fine-tunes are often named "…-llama-…".
  ['meta', /\bmeta\b|llama/, /llama/],
]

function icon(id: string): VendorIcon | null {
  const url = FILES[`../assets/vendors/${id}.svg`]
  return url ? { id, url, mono: MONO.has(id) } : null
}

export function vendorIcon(vendor: string, model: string): VendorIcon | null {
  const v = vendor.trim().toLowerCase()
  const m = model.toLowerCase()
  const rule = (v ? RULES.find(r => r[1].test(v)) : undefined) ?? RULES.find(r => r[2]?.test(m))
  return rule ? icon(rule[0]) : null
}

/** Every icon id with a rule (tests: each has its file). */
export const VENDOR_ICON_IDS = RULES.map(r => r[0])
