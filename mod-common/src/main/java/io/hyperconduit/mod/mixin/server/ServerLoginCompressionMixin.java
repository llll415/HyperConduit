package io.hyperconduit.mod.mixin.server;

import io.hyperconduit.mod.bridge.ServerCompressionBypass;
import net.minecraft.network.Connection;
import net.minecraft.server.MinecraftServer;
import net.minecraft.server.network.ServerLoginPacketListenerImpl;
import org.spongepowered.asm.mixin.Mixin;
import org.spongepowered.asm.mixin.Shadow;
import org.spongepowered.asm.mixin.Final;
import org.spongepowered.asm.mixin.injection.At;
import org.spongepowered.asm.mixin.injection.Redirect;

/**
 * Skips vanilla zlib for an authenticated HyperConduit tunnel stream that negotiated compression.
 *
 * <p>Returning a negative threshold from this single call site makes the surrounding
 * {@code if} false, so neither {@code ClientboundLoginCompressionPacket} is sent nor
 * {@code Connection.setupCompression} is installed. Every other connection (plain TCP, local or
 * memory connections, and {@code none}/legacy/unknown metadata) receives the configured threshold
 * unchanged.</p>
 */
@Mixin(ServerLoginPacketListenerImpl.class)
public abstract class ServerLoginCompressionMixin {
    @Shadow @Final private Connection connection;

    @Redirect(method = "verifyLoginAndFinishConnectionSetup(Lcom/mojang/authlib/GameProfile;)V", require = 1,
            at = @At(value = "INVOKE",
                    target = "Lnet/minecraft/server/MinecraftServer;getCompressionThreshold()I"))
    private int hyperconduit$compressionThreshold(MinecraftServer server) {
        int configured = server.getCompressionThreshold();
        Connection current = this.connection;
        return ServerCompressionBypass.threshold(current == null ? null : current.channel(), configured);
    }
}
