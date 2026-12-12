package book

import (
	"crypto/sha1"
	"encoding/hex"
	"io"
	"os"
)

// CalculateFileHash 计算文件的 SHA1 哈希
//
// 用途：
// - 为每本 PDF 生成唯一的标识符
// - 基于文件内容而非路径，确保文件移动后进度依然有效
//
// 参数：
//   - filePath: PDF 文件的完整路径
//
// 返回：
//   - string: 40 字符的十六进制哈希字符串
//   - error: 读取文件失败时的错误
//
// 示例：
//
//	hash, err := CalculateFileHash("C:\\books\\test.pdf")
//	// hash = "a1b2c3d4e5f6..." (40 字符)
func CalculateFileHash(filePath string) (string, error) {
	file, err := os.Open(filePath)
	if err != nil {
		return "", err
	}

	defer file.Close()
	hash := sha1.New()
	if _, err = io.Copy(hash, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}
