package assets

import (
	"io/fs"
	"net/url"
	"regexp"
	"strings"
)

type logoRule struct {
	pattern *regexp.Regexp
	name    string
}

func rule(pattern, name string) logoRule {
	return logoRule{regexp.MustCompile("(?i)" + pattern), name}
}

// Specific model variants precede families, following Pilot's model-logo.ts.
// Match model IDs, never user aliases; strip the local provider prefix first.
var modelRules = []logoRule{
	rule(`gpt-image`, "gpt_image_1"),
	rule(`gpt-3`, "gpt_3.5"), rule(`gpt-4|gpts`, "gpt_4"),
	rule(`(^|[/_-])o[134]($|[-_])`, "gpt_o1"),
	rule(`gpt-5\.1-codex-mini`, "gpt-5.1-codex-mini"),
	rule(`gpt-5\.1-codex`, "gpt-5.1-codex"), rule(`gpt-5\.1-chat`, "gpt-5.1-chat"),
	rule(`gpt-5\.1`, "gpt-5.1"),
	rule(`gpt-5-mini`, "gpt-5-mini"), rule(`gpt-5-nano`, "gpt-5-nano"),
	rule(`gpt-5-chat`, "gpt-5-chat"), rule(`gpt-5-codex`, "gpt-5-codex"),
	rule(`gpt-5`, "gpt-5"), rule(`gpt-6`, "gpt-6"),
	rule(`claude|anthropic-`, "claude"), rule(`deepseek`, "deepseek"),
	rule(`deepgemini`, "deepgemini"), rule(`kimigemini`, "kimigemini"),
	rule(`qwengemini`, "qwengemini"), rule(`seedgemini`, "seedgemini"),
	rule(`gemma`, "gemma"), rule(`gemini|veo`, "gemini"),
	rule(`qwen|qwq|qvq|wan-`, "qwen"), rule(`grok`, "grok"),
	rule(`kimi|moonshot|^k[23]($|[.-])`, "moonshot"),
	rule(`doubao|ep-202|seed`, "doubao"),
	rule(`chatglm`, "chatglm"), rule(`zhipu|cogview|glm`, "zhipu"),
	rule(`llama`, "llama"), rule(`codestral`, "codestral"),
	rule(`mixtral|mistral|ministral|magistral`, "mixtral"),
	rule(`yi-`, "yi"), rule(`ernie-|tao-`, "wenxin"),
	rule(`hunyuan`, "hunyuan"), rule(`sparkdesk|generalv`, "sparkdesk"),
	rule(`step`, "step"), rule(`minimax`, "minimax"), rule(`mimo`, "xiaomi"),
	rule(`cohere|command`, "cohere"), rule(`embedding`, "embedding"),
}

var providerLogos = map[string]string{
	"anthropic": "claude", "openai": "openai", "openai-responses": "openai", "openai-codex": "openai",
	"google": "gemini", "deepseek": "deepseek", "kimi-api": "moonshot", "kimi-coding": "moonshot", "moonshot": "moonshot",
	"zhipu": "zhipu", "zhipu-coding": "zhipu", "zhipu-coding-team": "zhipu",
	"minimax": "minimax", "ark-coding-plan": "doubao", "doubao": "doubao",
	"qwen": "qwen", "qwen-anthropic": "qwen", "qwen-token-plan": "qwen",
	"xiaomi": "xiaomi", "xiaomi-token-plan": "xiaomi", "xai": "grok", "x-ai": "grok",
	"mistral": "mixtral", "cohere": "cohere", "pilot": "pilot",
}

var hostLogos = map[string]string{
	"pilot.cool": "pilot", "anthropic.com": "claude", "openai.com": "openai",
	"moonshot.cn": "moonshot", "moonshot.ai": "moonshot", "kimi.com": "moonshot",
	"bigmodel.cn": "zhipu", "zhipuai.cn": "zhipu", "minimax.io": "minimax", "minimaxi.com": "minimax",
	"xiaomimimo.com": "xiaomi", "volces.com": "doubao", "volcengine.com": "doubao",
	"aliyuncs.com": "qwen", "deepseek.com": "deepseek", "googleapis.com": "gemini",
	"x.ai": "grok", "stepfun.com": "step", "cohere.com": "cohere", "cohere.ai": "cohere",
	"xfyun.cn": "sparkdesk", "lingyiwanwu.com": "yi",
}

func themedPath(name string, dark bool) string {
	if name == "" {
		name = "default"
	}
	if dark {
		if name == "openai" || name == "gpt_4" || name == "gpt_3.5" || name == "gpt_o1" {
			return "models/gpt_dark.png"
		}
		path := "models/" + name + "_dark.png"
		if _, err := fs.Stat(files, path); err == nil {
			return path
		}
	}
	return "models/" + name + ".png"
}

func modelPath(id, provider string, dark bool) string {
	if prefix, rest, ok := strings.Cut(id, "/"); ok {
		if provider == "" {
			provider = prefix
		}
		id = rest
	}
	for _, r := range modelRules {
		if r.pattern.MatchString(id) {
			return themedPath(r.name, dark)
		}
	}
	return providerPath(provider, "", dark)
}

func providerPath(provider, baseURL string, dark bool) string {
	provider = strings.ToLower(strings.TrimSpace(provider))
	name := providerLogos[provider]
	// A compatibility protocol is not a vendor identity. For custom providers,
	// use only a real hostname match, never a path/query containing a brand.
	if name == "" || provider == "anthropic" || provider == "openai-responses" {
		if u, err := url.Parse(baseURL); err == nil {
			host := strings.ToLower(u.Hostname())
			for domain, logo := range hostLogos {
				if host == domain || strings.HasSuffix(host, "."+domain) {
					name = logo
					break
				}
			}
		}
	}
	return themedPath(name, dark)
}
