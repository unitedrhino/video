// Package h264dec —— 位流缓冲区游标读取与 NAL 单元提取模块。
// Ported from h264bsd (Android Open Source Project, Apache 2.0) via oneam/h264bsd。
// 本文件对应 C 文件:h264bsd_byte_stream.c、h264bsd_stream.c、h264bsd_nal_unit.c。
//
// 移植说明:
//   - C 的调试宏 ASSERT/EPRINT/DEBUG/RANGE_CHECK 为空实现,翻译时删除(被删的
//     检查在各函数注释处标明);
//   - C 的字节游标指针(pStrmCurrPos/readPtr 等)以子切片游标表达,推进即
//     read = read[1:];h264bsdExtractNalUnit 的原地写回(writePtr)通过共享
//     底层数组的基址切片 + 写偏移表达,保持与 C 原地修改输入缓冲区一致的语义;
//   - h264bsdExtractNalUnit 的 C 形参名 len 与 Go 内置函数 len 冲突,改名 strmLen,
//     其余形参名与 C 一致。
package h264dec

// BYTE_STREAM_ERROR 字节流长度哨兵值(C: h264bsd_byte_stream.c 46 行)。
// C 版仅用于 ASSERT(len < BYTE_STREAM_ERROR) 检查,Go 版随 ASSERT 一并删除该
// 检查;保留常量仅供与 C 源对拍。
const BYTE_STREAM_ERROR = 0xFFFFFFFF

// H264bsdExtractNalUnit 从字节流缓冲区提取一个 NAL 单元,并去除仿真预防字节
// (emulation prevention bytes)。与 C 版一致,直接在输入缓冲区上原地写回:
// 若流中存在仿真预防字节,调用方传入的 pByteStream 底层数组内容会被修改。
//
// 缓冲区内容假定要么恰好是一个独立 NAL 单元(无起始码前缀),要么是 Annex B
// 字节流格式(0x000001/0x000000 起始,内嵌一个或多个 NAL 单元);按缓冲区
// 起始字节自动判别。
//
// 参数:
//   - pByteStream:字节流缓冲区(对应 C 形参 pByteStream)
//   - strmLen:缓冲区长度,字节数(对应 C 形参 len)
//   - pStrmData:出参,流缓冲区游标信息存于此
//   - readBytes:出参,本次从流缓冲区"消费"的字节数
//
// 返回 HANTRO_OK 成功;HANTRO_NOK 字节流错误。
// C 版 ASSERT(pByteStream/len/pStrmData 非空、len < BYTE_STREAM_ERROR)已删除。
//
// C: h264bsd_byte_stream.c 81 行 h264bsdExtractNalUnit
func H264bsdExtractNalUnit(pByteStream []u8, strmLen u32, pStrmData *StrmDataT, readBytes *u32) u32 {

	// 变量(C: 87-93 行)
	var i, tmp u32
	var byteCount, initByteCount u32
	var zeroCount u32
	var byte u8
	var hasEmulation u32 = HANTRO_FALSE
	var invalidStream u32 = HANTRO_FALSE
	// C 的 readPtr/writePtr 游标分别以子切片 read、基址切片 buf + 写偏移
	// writeOff 表达,在下方使用处赋值。

	/* Code */

	// byte stream format if starts with 0x000001 or 0x000000
	if strmLen > 3 && pByteStream[0] == 0x00 && pByteStream[1] == 0x00 &&
		(pByteStream[2]&0xFE) == 0x00 {
		// search for NAL unit start point, i.e. point after first start code
		// prefix in the stream
		zeroCount = 2
		byteCount = 2
		read := pByteStream[2:] // C: readPtr = pByteStream + 2
		for {
			byte = read[0]
			read = read[1:] // C: readPtr++
			byteCount++

			if byteCount == strmLen {
				// no start code prefix found -> error
				*readBytes = strmLen
				return HANTRO_NOK
			}

			if byte == 0 {
				zeroCount++
			} else if byte == 0x01 && zeroCount >= 2 {
				break
			} else {
				zeroCount = 0
			}
		}

		initByteCount = byteCount

		// determine size of the NAL unit. Search for next start code prefix
		// or end of stream and ignore possible trailing zero bytes
		zeroCount = 0
		for {
			byte = read[0]
			read = read[1:] // C: readPtr++
			byteCount++
			if byte == 0 {
				zeroCount++
			}

			if byte == 0x03 && zeroCount == 2 {
				hasEmulation = HANTRO_TRUE
			}

			if byte == 0x01 && zeroCount >= 2 {
				pStrmData.StrmBuffSize = byteCount - initByteCount - zeroCount - 1
				zeroCount -= MIN(zeroCount, u32(3))
				break
			} else if byte != 0 {
				if zeroCount >= 3 {
					invalidStream = HANTRO_TRUE
				}
				zeroCount = 0
			}

			if byteCount == strmLen {
				pStrmData.StrmBuffSize = byteCount - initByteCount - zeroCount
				break
			}
		}
	} else {
		// separate NAL units as input -> just set stream params
		initByteCount = 0
		zeroCount = 0
		pStrmData.StrmBuffSize = strmLen
		hasEmulation = HANTRO_TRUE
	}

	pStrmData.PStrmBuffStart = pByteStream[initByteCount:] // C: pByteStream + initByteCount
	pStrmData.PStrmCurrPos = pStrmData.PStrmBuffStart
	pStrmData.BitPosInWord = 0
	pStrmData.StrmBuffReadBits = 0

	// return number of bytes "consumed"
	*readBytes = pStrmData.StrmBuffSize + initByteCount + zeroCount

	if invalidStream != HANTRO_FALSE {
		return HANTRO_NOK
	}

	// remove emulation prevention bytes before rbsp processing
	if hasEmulation != HANTRO_FALSE {
		tmp = pStrmData.StrmBuffSize
		read := pStrmData.PStrmBuffStart // C: readPtr = writePtr = pStrmData->pStrmBuffStart
		buf := pStrmData.PStrmBuffStart  // C: writePtr 的基址缓冲区(与读游标共享底层数组)
		writeOff := u32(0)               // C: writePtr 相对基址的字节偏移
		zeroCount = 0
		// C 原文 for (i = tmp; i--;) 在判定后自减,进入循环体时 C 的 i 已比
		// 此处的 i 小 1;ci 即 C 循环体内 i 的取值(从 tmp-1 递减到 0)
		for i = tmp; i != 0; i-- {
			ci := i - 1
			if zeroCount == 2 && read[0] == 0x03 {
				// emulation prevention byte shall be followed by one of the
				// following bytes: 0x00, 0x01, 0x02, 0x03. This implies that
				// emulation prevention 0x03 byte shall not be the last byte
				// of the stream.
				if ci == 0 || read[1] > 0x03 {
					return HANTRO_NOK
				}

				// do not write emulation prevention byte
				read = read[1:] // C: readPtr++
				zeroCount = 0
			} else {
				// NAL unit shall not contain byte sequences 0x000000,
				// 0x000001 or 0x000002
				if zeroCount == 2 && read[0] <= 0x02 {
					return HANTRO_NOK
				}

				if read[0] == 0 {
					zeroCount++
				} else {
					zeroCount = 0
				}

				// C: *writePtr++ = *readPtr++(原地写回,共享底层数组)
				buf[writeOff] = read[0]
				writeOff++
				read = read[1:] // C: readPtr++
			}
		}

		// (readPtr - writePtr) indicates number of "removed" emulation
		// prevention bytes -> subtract from stream buffer size
		pStrmData.StrmBuffSize -= u32(len(buf)) - u32(len(read)) - writeOff
	}

	return HANTRO_OK
}

// H264bsdGetBits 从位流缓冲区读取并移除 numBits 个位。
// 返回读取的位值;位流剩余位不足时返回 END_OF_STREAM。
// C 版 ASSERT(pStrmData 非空、numBits < 32)已删除。
//
// C: h264bsd_stream.c 73 行 h264bsdGetBits
func H264bsdGetBits(pStrmData *StrmDataT, numBits u32) u32 {

	var out u32

	out = H264bsdShowBits32(pStrmData) >> (32 - numBits)

	if H264bsdFlushBits(pStrmData, numBits) == HANTRO_OK {
		return out
	} else {
		return END_OF_STREAM
	}
}

// H264bsdShowBits32 从位流缓冲区读取 32 位但不移除(游标保持不动)。
// 流中读到的第一位是返回值的最高位(MSB);若缓冲区内剩余位不足 32,越出
// 流末尾的位以 0 填充。C 版 ASSERT(游标非空、bitPosInWord < 8 且与
// strmBuffReadBits 低 3 位一致)已删除。
//
// C: h264bsd_stream.c 116 行 h264bsdShowBits32
func H264bsdShowBits32(pStrmData *StrmDataT) u32 {

	var bits, shift i32
	var out u32
	var pStrm []u8

	pStrm = pStrmData.PStrmCurrPos // C: pStrm = pStrmData->pStrmCurrPos(游标)

	// number of bits left in the buffer
	bits = i32(pStrmData.StrmBuffSize)*8 - i32(pStrmData.StrmBuffReadBits)

	// at least 32-bits in the buffer
	if bits >= 32 {
		bitPosInWord := pStrmData.BitPosInWord
		out = (u32(pStrm[0]) << 24) | (u32(pStrm[1]) << 16) |
			(u32(pStrm[2]) << 8) | u32(pStrm[3])

		if bitPosInWord != 0 {
			byte := u32(pStrm[4])
			tmp := u32(8 - bitPosInWord)
			out <<= bitPosInWord
			out |= byte >> tmp
		}
		return out
	} else if bits > 0 {
		// at least one bit in the buffer
		shift = i32(24 + pStrmData.BitPosInWord)
		out = u32(pStrm[0]) << shift
		pStrm = pStrm[1:] // C: *pStrm++
		bits -= i32(8 - pStrmData.BitPosInWord)
		for bits > 0 {
			shift -= 8
			out |= u32(pStrm[0]) << shift
			pStrm = pStrm[1:] // C: *pStrm++
			bits -= 8
		}
		return out
	}
	return 0
}

// H264bsdFlushBits 从位流缓冲区移除(跳过)numBits 个位,推进读取游标。
// 返回 HANTRO_OK 成功;剩余位不足时返回 END_OF_STREAM。
// C 版 ASSERT(缓冲区指针非空、bitPosInWord < 8 且与 strmBuffReadBits 低 3 位
// 一致)已删除;翻译取非 H264DEC_NEON 条件编译分支。
//
// C: h264bsd_stream.c 189 行 h264bsdFlushBits
func H264bsdFlushBits(pStrmData *StrmDataT, numBits u32) u32 {

	pStrmData.StrmBuffReadBits += numBits
	pStrmData.BitPosInWord = pStrmData.StrmBuffReadBits & 0x7
	if pStrmData.StrmBuffReadBits <= 8*pStrmData.StrmBuffSize {
		// C: pStrmCurrPos = pStrmBuffStart + (strmBuffReadBits >> 3)
		pStrmData.PStrmCurrPos = pStrmData.PStrmBuffStart[pStrmData.StrmBuffReadBits>>3:]
		return HANTRO_OK
	} else {
		return END_OF_STREAM
	}
}

// H264bsdIsByteAligned 检查当前位流读取位置是否字节对齐。
// 返回 HANTRO_TRUE 对齐;HANTRO_FALSE 未对齐。
//
// C: h264bsd_stream.c 230 行 h264bsdIsByteAligned
func H264bsdIsByteAligned(pStrmData *StrmDataT) u32 {

	if pStrmData.BitPosInWord == 0 {
		return HANTRO_TRUE
	} else {
		return HANTRO_FALSE
	}
}

// H264bsdDecodeNalUnit 解码 NAL 单元头信息(forbidden_zero_bit、nal_ref_idc、
// nal_unit_type),结果存入 pNalUnit。
// 返回 HANTRO_OK 成功;HANTRO_NOK NAL 单元头非法。
// C 版 ASSERT(pStrmData/pNalUnit 非空、bitPosInWord == 0)已删除。
//
// C: h264bsd_nal_unit.c 69 行 h264bsdDecodeNalUnit
func H264bsdDecodeNalUnit(pStrmData *StrmDataT, pNalUnit *NalUnitT) u32 {

	// 变量(C: 74 行)
	var tmp u32

	/* Code */

	// forbidden_zero_bit (not checked to be zero, errors ignored)
	tmp = H264bsdGetBits(pStrmData, 1)
	// Assuming that NAL unit starts from byte boundary -> don't have to check
	// following 7 bits for END_OF_STREAM
	if tmp == END_OF_STREAM {
		return HANTRO_NOK
	}

	tmp = H264bsdGetBits(pStrmData, 2)
	pNalUnit.NalRefIdc = tmp

	tmp = H264bsdGetBits(pStrmData, 5)
	pNalUnit.NalUnitType = NalUnitTypeE(tmp)

	// data partitioning NAL units not supported
	if tmp == 2 || tmp == 3 || tmp == 4 {
		return HANTRO_NOK
	}

	// nal_ref_idc shall not be zero for these nal_unit_types
	if (tmp == NAL_SEQ_PARAM_SET || tmp == NAL_PIC_PARAM_SET ||
		tmp == NAL_CODED_SLICE_IDR) && pNalUnit.NalRefIdc == 0 {
		return HANTRO_NOK
	} else if (tmp == NAL_SEI || tmp == NAL_ACCESS_UNIT_DELIMITER ||
		tmp == NAL_END_OF_SEQUENCE || tmp == NAL_END_OF_STREAM ||
		tmp == NAL_FILLER_DATA) && pNalUnit.NalRefIdc != 0 {
		// nal_ref_idc shall be zero for these nal_unit_types
		return HANTRO_NOK
	}

	return HANTRO_OK
}
