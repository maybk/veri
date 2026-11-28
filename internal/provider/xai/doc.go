// Package xai 实现基于 xAI Responses API（web_search / x_search）的联网综合回答适配器（core.Answerer）。
//
// 依赖边界：仅依赖标准库、internal/{core,httpx,keypool,llmwire,llmwire/responses,spec,textnorm}，不依赖其他厂商包或上层路由。
package xai
