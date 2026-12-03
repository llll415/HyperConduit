package io.hyperconduit.mod.mixin.client;

import io.hyperconduit.sidecar.TunnelAttributes;
import io.netty.buffer.ByteBuf;
import io.netty.channel.ChannelHandlerContext;
import io.netty.handler.codec.CorruptedFrameException;
import net.minecraft.network.Varint21FrameDecoder;
import org.spongepowered.asm.mixin.Mixin;
import org.spongepowered.asm.mixin.injection.At;
import org.spongepowered.asm.mixin.injection.Inject;
import org.spongepowered.asm.mixin.injection.callback.CallbackInfo;

import java.util.List;

@Mixin(Varint21FrameDecoder.class)
abstract class TunnelFrameDecoderMixin {
    @Inject(method = "decode", at = @At("HEAD"), cancellable = true)
    private void hyperconduit$decodeExtendedFrame(ChannelHandlerContext context, ByteBuf input,
                                                  List<Object> output, CallbackInfo callback) {
        if (!Boolean.TRUE.equals(context.channel().attr(TunnelAttributes.TUNNEL).get())
                || !Boolean.TRUE.equals(context.channel().attr(io.hyperconduit.mod.bridge.TunnelMetrics.CLIENT).get())
                || input.readableBytes() < 3) return;
        int start = input.readerIndex();
        if ((input.getByte(start) & input.getByte(start + 1) & input.getByte(start + 2) & 0x80) == 0) return;

        callback.cancel();
        if (input.readableBytes() < 4) return;
        int fourth = input.getUnsignedByte(start + 3);
        int length = (input.getByte(start) & 0x7f)
                | ((input.getByte(start + 1) & 0x7f) << 7)
                | ((input.getByte(start + 2) & 0x7f) << 14)
                | ((fourth & 0x7f) << 21);
        if ((fourth & 0x80) != 0 || length <= 0x1fffff || length > 8 * 1024 * 1024) {
            throw new CorruptedFrameException("Invalid HyperConduit extended frame length");
        }
        if (input.readableBytes() - 4 < length) return;
        input.skipBytes(4);
        output.add(input.readRetainedSlice(length));
    }
}
