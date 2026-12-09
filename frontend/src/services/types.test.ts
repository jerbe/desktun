import { describe, expect, it } from 'vitest'
import { bytes, duration } from './types'

describe('真实指标格式化', () => {
  it('使用一致的二进制流量单位', () => { expect(bytes(1024)).toBe('1.0 KB'); expect(bytes(0, true)).toBe('0 B/s'); expect(bytes(-2)).toBe('0 B') })
  it('空时间和断开状态不显示虚假的连接时长', () => { expect(duration('', Date.now())).toBe('00:00:00'); expect(duration('0001-01-01T00:00:00Z', Date.now())).toBe('00:00:00') })
  it('正确格式化连接时长', () => { const start = '2026-01-01T00:00:00Z'; expect(duration(start, Date.parse(start) + 3661000)).toBe('01:01:01') })
})
