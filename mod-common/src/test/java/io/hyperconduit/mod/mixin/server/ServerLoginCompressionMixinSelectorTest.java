package io.hyperconduit.mod.mixin.server;

import net.minecraft.network.Connection;
import net.minecraft.server.network.ServerLoginPacketListenerImpl;
import org.junit.jupiter.api.Test;
import org.objectweb.asm.ClassReader;
import org.objectweb.asm.ClassVisitor;
import org.objectweb.asm.MethodVisitor;
import org.objectweb.asm.Opcodes;
import org.spongepowered.asm.mixin.injection.At;
import org.spongepowered.asm.mixin.injection.Redirect;

import java.io.InputStream;
import java.lang.reflect.Method;
import java.util.Arrays;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertNotNull;
import static org.junit.jupiter.api.Assertions.assertTrue;

/**
 * Offline guard for the mapped NeoForge 1.21.1 login-compression call site.
 *
 * <p>The handler redirects the {@code MinecraftServer.getCompressionThreshold()} invocation inside
 * {@code verifyLoginAndFinishConnectionSetup}. A negative return makes the surrounding vanilla
 * condition false, which skips both the packet send and the later {@code setupCompression} install.
 * This test fails if a mapping or NeoForge patch moves that call without us noticing.</p>
 */
class ServerLoginCompressionMixinSelectorTest {

    private static final String VANILLA_METHOD = "verifyLoginAndFinishConnectionSetup";
    private static final String VANILLA_DESCRIPTOR = "(Lcom/mojang/authlib/GameProfile;)V";
    private static final String THRESHOLD_OWNER = "net/minecraft/server/MinecraftServer";
    private static final String THRESHOLD_NAME = "getCompressionThreshold";
    private static final String THRESHOLD_DESCRIPTOR = "()I";
    private static final String THRESHOLD_TARGET =
            "Lnet/minecraft/server/MinecraftServer;getCompressionThreshold()I";

    @Test
    void redirectTargetsTheActualVanillaThresholdInvocation() throws Exception {
        Method handler = Arrays.stream(ServerLoginCompressionMixin.class.getDeclaredMethods())
                .filter(method -> method.getAnnotation(Redirect.class) != null)
                .findFirst()
                .orElseThrow(() -> new AssertionError("missing @Redirect handler"));

        Redirect redirect = handler.getAnnotation(Redirect.class);
        assertNotNull(redirect);
        assertEquals(VANILLA_METHOD + VANILLA_DESCRIPTOR, redirect.method()[0]);
        assertEquals(1, redirect.require(), "the mapped call site must be present exactly once per execution path");
        At at = redirect.at();
        assertEquals("INVOKE", at.value());
        assertEquals(THRESHOLD_TARGET, at.target());
    }

    @Test
    void vanillaMethodStillCallsTheMappedThreshold() {
        byte[] vanilla = readResource("net/minecraft/server/network/ServerLoginPacketListenerImpl");
        assertTrue(thresholdCalls(vanilla, VANILLA_METHOD, VANILLA_DESCRIPTOR) >= 1,
                "the mapped login method no longer calls MinecraftServer.getCompressionThreshold()");
    }

    @Test
    void shadowFieldAndMethodMatchTheMappedVanillaClass() throws Exception {
        var field = ServerLoginPacketListenerImpl.class.getDeclaredField("connection");
        assertEquals(Connection.class, field.getType());

        var method = ServerLoginPacketListenerImpl.class.getDeclaredMethod(
                VANILLA_METHOD, com.mojang.authlib.GameProfile.class);
        assertTrue(java.lang.reflect.Modifier.isPrivate(method.getModifiers()),
                "the redirected login method is expected to stay private");
    }

    private static int thresholdCalls(byte[] bytes, String methodName, String descriptor) {
        int[] count = {0};
        new ClassReader(bytes).accept(new ClassVisitor(Opcodes.ASM9) {
            @Override
            public MethodVisitor visitMethod(int access, String name, String desc,
                                             String signature, String[] exceptions) {
                if (!name.equals(methodName) || !desc.equals(descriptor)) return null;
                return new MethodVisitor(Opcodes.ASM9) {
                    @Override
                    public void visitMethodInsn(int opcode, String owner, String calledName,
                                                String calledDescriptor, boolean isInterface) {
                        if (opcode == Opcodes.INVOKEVIRTUAL
                                && owner.equals(THRESHOLD_OWNER)
                                && calledName.equals(THRESHOLD_NAME)
                                && calledDescriptor.equals(THRESHOLD_DESCRIPTOR)) {
                            count[0]++;
                        }
                    }
                };
            }
        }, ClassReader.SKIP_DEBUG | ClassReader.SKIP_FRAMES);
        return count[0];
    }

    private static byte[] readResource(String className) {
        String resource = className + ".class";
        try (InputStream in = ServerLoginCompressionMixinSelectorTest.class.getClassLoader()
                .getResourceAsStream(resource)) {
            assertNotNull(in, "missing class resource " + resource);
            return in.readAllBytes();
        } catch (Exception failure) {
            throw new AssertionError(failure);
        }
    }
}
