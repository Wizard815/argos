package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestNode_CudaGPUEnv(t *testing.T) {
	pick := map[string]string{"HIP_VISIBLE_DEVICES": "1"}
	assert.Equal(t, []string{"CUDA_VISIBLE_DEVICES=1"}, cudaGPUEnv(pick, "cuda"))
	assert.Nil(t, cudaGPUEnv(pick, "rocm"))
	assert.Nil(t, cudaGPUEnv(map[string]string{"HIP_VISIBLE_DEVICES": "1", "CUDA_VISIBLE_DEVICES": "0"}, "cuda"))
	assert.Nil(t, cudaGPUEnv(map[string]string{}, "cuda"))
}
