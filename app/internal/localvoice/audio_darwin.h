int shalom_mic_status(void);
int shalom_mic_allow(void);
char *shalom_engine_start(int raw); // raw: no echo cancelling or clean-up. // NULL, or why not (free it)
void shalom_engine_stop(void);
int shalom_play(const char *path, int clip);
void shalom_play_stop(void);
void shalom_say(const char *text, int id, float speed);
void shalom_main_loop(void);
