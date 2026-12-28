void *shalom_ml_load(const char *path, char **why); // a compiled Core ML model, on the CPU; NULL and why (free it)
void shalom_ml_free(void *model);
// Runs a model on up to two float inputs, told apart by their number of dimensions, and copies its one
// output (outLen floats, row by row). Returns 0, or 1 when it failed.
int shalom_ml_run(void *model, const float *a, const int *aDims, int aN, const float *b, const int *bDims, int bN, float *out, int outLen);
