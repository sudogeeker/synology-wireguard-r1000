/* Sign only the lab's own initramfs with a lab-generated libhydrogen key. */
#include <hydrogen.h>
#include <stdio.h>
#include <sys/stat.h>

int main(int argc, char **argv)
{
    hydro_sign_keypair pair;
    umask(0077);
    if (hydro_init() != 0 || argc != 2)
        return 1;

    FILE *keys = fopen(argv[1], "rb");
    if (!keys) {
        keys = fopen(argv[1], "wbx");
        if (!keys)
            return 1;
        hydro_sign_keygen(&pair);
        if (fwrite(&pair, sizeof(pair), 1, keys) != 1 || fclose(keys))
            return 1;
        for (size_t i = 0; i < sizeof(pair.pk); ++i)
            printf("0x%02x,", pair.pk[i]);
        return 0;
    }

    if (fread(&pair, sizeof(pair), 1, keys) != 1 || fclose(keys))
        return 1;
    hydro_sign_state state;
    unsigned char buf[65536], sig[hydro_sign_BYTES];
    if (hydro_sign_init(&state, "synology"))
        return 1;
    size_t n;
    while ((n = fread(buf, 1, sizeof(buf), stdin))) {
        if (hydro_sign_update(&state, buf, n) || fwrite(buf, 1, n, stdout) != n)
            return 1;
    }
    if (ferror(stdin) || hydro_sign_final_create(&state, sig, pair.sk))
        return 1;
    return fwrite(sig, sizeof(sig), 1, stdout) != 1;
}
