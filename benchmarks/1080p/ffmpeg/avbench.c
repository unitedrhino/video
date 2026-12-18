/*
 * Linux FFmpeg 7.1.x 裸 HEVC 并发转码对照测试器。
 * 每个输出线程独立打开同一 HEVC 文件，软件解码后使用 libx264 编码为裸 H.264。
 * 使用配套的 1920x1080、30fps、yuv420p 输入，按固定 30fps 编码，输出需为独立新路径。
 * 编译时链接 libavformat、libavcodec、libavutil 和 pthread。
 */
#define _POSIX_C_SOURCE 200809L
#include <errno.h>
#include <libavcodec/avcodec.h>
#include <libavformat/avformat.h>
#include <libavutil/avutil.h>
#include <libavutil/opt.h>
#include <pthread.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#define W 1920
#define H 1080
#define FPS 30

typedef struct {
    const char *input;
    const char *output;
    const char *crf;
    int result;
    long long decoded;
} Job;

/* 把 FFmpeg 错误码转为便于诊断的文本。 */
static void report_error(const char *where, int err)
{
    char text[AV_ERROR_MAX_STRING_SIZE];
    av_strerror(err, text, sizeof(text));
    fprintf(stderr, "%s: %s\n", where, text);
}

/* 将编码器当前可取出的全部包写入裸 H.264 输出；ctx、fmt、pkt 均由调用方持有。 */
static int drain_encoder(AVCodecContext *ctx, AVFormatContext *fmt, AVPacket *pkt)
{
    int ret;
    while ((ret = avcodec_receive_packet(ctx, pkt)) >= 0) {
        ret = av_interleaved_write_frame(fmt, pkt);
        av_packet_unref(pkt);
        if (ret < 0) return ret;
    }
    return ret == AVERROR(EAGAIN) || ret == AVERROR_EOF ? 0 : ret;
}

/* 单路独立解复用、解码和编码；成功返回 0，失败记录错误并返回非零。 */
static void *run_job(void *opaque)
{
    Job *job = opaque;
    AVFormatContext *in = NULL, *out = NULL;
    AVCodecContext *dec = NULL, *enc = NULL;
    AVPacket *ip = NULL, *op = NULL;
    AVFrame *frame = NULL;
    AVDictionary *opts = NULL;
    int ret = 0, header = 0, eof = 0, stream = -1;
    int sar_num = 1, sar_den = 1;
    long long next_pts = 0;

    ret = avformat_open_input(&in, job->input, NULL, NULL);
    if (ret < 0) goto fail;
    ret = avformat_find_stream_info(in, NULL);
    if (ret < 0) goto fail;
    for (unsigned i = 0; i < in->nb_streams; ++i) {
        if (in->streams[i]->codecpar->codec_type == AVMEDIA_TYPE_VIDEO) {
            stream = (int)i;
            break;
        }
    }
    if (stream < 0 || in->streams[stream]->codecpar->codec_id != AV_CODEC_ID_HEVC) {
        ret = AVERROR(EINVAL); goto fail;
    }
    AVStream *vs = in->streams[stream];
    const AVCodec *decoder = avcodec_find_decoder(AV_CODEC_ID_HEVC);
    if (!decoder) { ret = AVERROR_DECODER_NOT_FOUND; goto fail; }
    dec = avcodec_alloc_context3(decoder);
    if (!dec) { ret = AVERROR(ENOMEM); goto fail; }
    ret = avcodec_parameters_to_context(dec, vs->codecpar);
    if (ret < 0) goto fail;
    dec->thread_count = 1;
    ret = avcodec_open2(dec, decoder, NULL);
    if (ret < 0) goto fail;

    const AVCodec *encoder = avcodec_find_encoder_by_name("libx264");
    if (!encoder) { ret = AVERROR_ENCODER_NOT_FOUND; goto fail; }
    ret = avformat_alloc_output_context2(&out, NULL, "h264", job->output);
    if (ret < 0) goto fail;
    enc = avcodec_alloc_context3(encoder);
    if (!enc) { ret = AVERROR(ENOMEM); goto fail; }
    enc->width = W;
    enc->height = H;
    enc->pix_fmt = AV_PIX_FMT_YUV420P;
    enc->time_base = (AVRational){1, FPS};
    enc->framerate = (AVRational){FPS, 1};
    enc->sample_aspect_ratio = vs->sample_aspect_ratio.num ? vs->sample_aspect_ratio : (AVRational){1, 1};
    enc->thread_count = 1;
    enc->gop_size = 60;
    enc->max_b_frames = 0;
    enc->profile = FF_PROFILE_H264_MAIN;
    av_dict_set(&opts, "preset", "veryfast", 0);
    av_dict_set(&opts, "tune", "zerolatency", 0);
    av_dict_set(&opts, "crf", job->crf, 0);
    av_dict_set(&opts, "x264-params", "scenecut=0", 0);
    ret = avcodec_open2(enc, encoder, &opts);
    av_dict_free(&opts);
    if (ret < 0) goto fail;
    AVStream *os = avformat_new_stream(out, NULL);
    if (!os) { ret = AVERROR(ENOMEM); goto fail; }
    os->time_base = enc->time_base;
    os->sample_aspect_ratio = enc->sample_aspect_ratio;
    ret = avcodec_parameters_from_context(os->codecpar, enc);
    if (ret < 0) goto fail;
    if (!(out->oformat->flags & AVFMT_NOFILE)) {
        ret = avio_open(&out->pb, job->output, AVIO_FLAG_WRITE);
        if (ret < 0) goto fail;
    }
    ret = avformat_write_header(out, NULL);
    if (ret < 0) goto fail;
    header = 1;
    ip = av_packet_alloc(); op = av_packet_alloc(); frame = av_frame_alloc();
    if (!ip || !op || !frame) { ret = AVERROR(ENOMEM); goto fail; }

    for (;;) {
        /* 先取尽当前解码器可输出的帧，再读取下一包，避免 EAGAIN 时丢包。 */
        ret = avcodec_receive_frame(dec, frame);
        if (ret == AVERROR_EOF) { ret = 0; break; }
        if (ret == AVERROR(EAGAIN)) {
            if (eof) { ret = AVERROR_BUG; goto fail; }
            ret = av_read_frame(in, ip);
            if (ret == AVERROR_EOF) {
                eof = 1;
                ret = avcodec_send_packet(dec, NULL);
            } else if (ret >= 0) {
                if (ip->stream_index == stream) ret = avcodec_send_packet(dec, ip);
                else ret = 0;
                av_packet_unref(ip);
            }
            if (ret < 0) goto fail;
            continue;
        }
        if (ret < 0) goto fail;
        if (frame->width != W || frame->height != H || frame->format != AV_PIX_FMT_YUV420P) {
            av_frame_unref(frame); ret = AVERROR(EINVAL); goto fail;
        }
        if (frame->sample_aspect_ratio.num > 0 && frame->sample_aspect_ratio.den > 0) {
            sar_num = frame->sample_aspect_ratio.num;
            sar_den = frame->sample_aspect_ratio.den;
        }
        frame->sample_aspect_ratio = (AVRational){sar_num, sar_den};
        // 解码器交付的是显示顺序，输出帧类型交给禁用 B 帧的 x264 决定。
        frame->pts = next_pts++;
        frame->pict_type = AV_PICTURE_TYPE_NONE;
        frame->duration = 1;
        job->decoded++;
        ret = avcodec_send_frame(enc, frame);
        av_frame_unref(frame);
        if (ret < 0) goto fail;
        ret = drain_encoder(enc, out, op);
        if (ret < 0) goto fail;
    }
    ret = avcodec_send_frame(enc, NULL);
    if (ret < 0 && ret != AVERROR_EOF) goto fail;
    ret = drain_encoder(enc, out, op);
    if (ret < 0) goto fail;
    ret = av_write_trailer(out);
    if (ret < 0) goto fail;
    header = 0;
    if (!job->decoded) { ret = AVERROR_INVALIDDATA; goto fail; }
    job->result = 0;
    fprintf(stderr, "%s: 解码帧数 %lld\n", job->output, job->decoded);
    goto done;

fail:
    if (ret < 0) report_error(job->output, ret);
    job->result = 1;
    if (header) av_write_trailer(out);
done:
    av_dict_free(&opts);
    av_packet_free(&ip); av_packet_free(&op); av_frame_free(&frame);
    avcodec_free_context(&dec); avcodec_free_context(&enc);
    if (out && !(out->oformat->flags & AVFMT_NOFILE) && out->pb) avio_closep(&out->pb);
    avformat_free_context(out);
    avformat_close_input(&in);
    return NULL;
}

/* 校验固定命令行规格并为每个输出启动一条独立 pthread。 */
int main(int argc, char **argv)
{
    char *end = NULL;
    av_log_set_level(AV_LOG_ERROR);
    if (argc < 4) {
        fprintf(stderr, "用法: %s input.h265 CRF output1.h264 [output2.h264 ...]\n", argv[0]);
        return 2;
    }
    errno = 0;
    double crf = strtod(argv[2], &end);
    if (errno || end == argv[2] || *end || !(crf >= 0 && crf <= 51)) {
        fprintf(stderr, "CRF 必须在 0 到 51 之间\n");
        return 2;
    }
    int count = argc - 3;
    pthread_t *threads = calloc((size_t)count, sizeof(*threads));
    unsigned char *started = calloc((size_t)count, sizeof(*started));
    Job *jobs = calloc((size_t)count, sizeof(*jobs));
    if (!threads || !started || !jobs) { free(threads); free(started); free(jobs); return 1; }
    int failed = 0;
    for (int i = 0; i < count; ++i) {
        jobs[i] = (Job){.input = argv[1], .output = argv[i + 3], .crf = argv[2], .result = 1};
        int e = pthread_create(&threads[i], NULL, run_job, &jobs[i]);
        if (e) {
            fprintf(stderr, "pthread_create: %s\n", strerror(e));
            jobs[i].result = 1;
            failed = 1;
        } else started[i] = 1;
    }
    for (int i = 0; i < count; ++i) {
        if (started[i]) pthread_join(threads[i], NULL);
        if (jobs[i].result) failed = 1;
    }
    free(jobs); free(started); free(threads);
    return failed ? 1 : 0;
}
