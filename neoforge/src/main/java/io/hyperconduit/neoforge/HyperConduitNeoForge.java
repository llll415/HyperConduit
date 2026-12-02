package io.hyperconduit.neoforge;

import io.hyperconduit.mod.config.ConfigHolder;
import io.hyperconduit.mod.config.ConfigErrorText;
import io.hyperconduit.mod.config.HyperConduitConfig;
import net.neoforged.fml.common.Mod;
import net.neoforged.fml.ModContainer;
import net.neoforged.fml.loading.FMLPaths;
import org.apache.maven.artifact.versioning.DefaultArtifactVersion;

import java.nio.file.Path;

/**
 * NeoForge entrypoint: registers the config directory and logs the current on-disk config.
 *
 * <p>Everything else — the mixins, the tunnel channels, the congestion control — lives in the
 * loader-agnostic {@code mod-common} module. This class only exists because NeoForge needs a
 * {@link Mod}-annotated class to instantiate, and because the config directory is a loader concept
 * the shared code cannot reach on its own.
 */
@Mod("hyperconduit")
public final class HyperConduitNeoForge {

    public HyperConduitNeoForge(ModContainer container) {
        Path configDir = FMLPaths.CONFIGDIR.get();
        var version = container.getModInfo().getVersion();
        HyperConduitConfig config;
        try {
            config = ConfigHolder.initialize(configDir, version.toString(),
                    stored -> version.compareTo(new DefaultArtifactVersion(stored)) < 0);
        } catch (IllegalStateException failure) {
            throw new IllegalStateException(ConfigErrorText.describe(failure));
        }
        System.out.println("[HyperConduit] config: " + config);
        if (!config.enabled) {
            System.out.println("[HyperConduit] the tunnel is DISABLED, so connections behave exactly "
                    + "as vanilla. Enable it from the multiplayer or LAN HyperConduit settings screen.");
        }
    }
}
