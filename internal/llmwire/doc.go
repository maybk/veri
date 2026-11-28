// Package llmwire 提供纯 Go、零外部 SDK 依赖的大模型标准流式协议骨架与公共原语（错误提取、安全引用索引与角标重写）。
//
// 依赖边界：仅依赖标准库与 internal/{core,httpx,mdscan,spec,textnorm,urlnorm}，
// 严禁反向依赖 internal/provider/*、router、config、app、cli 或 mcpserver。
package llmwire
