# Template for Diffora-dev/homebrew-tap/Formula/diffora.rb.
# render.sh fills in the version and checksums; the release workflow runs it on
# every tag.
class Diffora < Formula
  desc "Draws a repo as a metro-style map and lights up what a PR changed"
  homepage "https://github.com/Diffora-dev/diffora"
  license "Apache-2.0"

  head do
    url "https://github.com/Diffora-dev/diffora.git", branch: "main"
    depends_on "go" => :build
  end

  on_macos do
    on_arm do
      url "https://github.com/Diffora-dev/diffora/releases/download/v__VERSION__/diffora-darwin-arm64.tar.gz"
      sha256 "__SHA256_DARWIN_ARM64__"
    end
    on_intel do
      url "https://github.com/Diffora-dev/diffora/releases/download/v__VERSION__/diffora-darwin-amd64.tar.gz"
      sha256 "__SHA256_DARWIN_AMD64__"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/Diffora-dev/diffora/releases/download/v__VERSION__/diffora-linux-arm64.tar.gz"
      sha256 "__SHA256_LINUX_ARM64__"
    end
    on_intel do
      url "https://github.com/Diffora-dev/diffora/releases/download/v__VERSION__/diffora-linux-amd64.tar.gz"
      sha256 "__SHA256_LINUX_AMD64__"
    end
  end

  def install
    # --HEAD builds from source; releases ship a prebuilt binary.
    if build.head?
      system "go", "build", *std_go_args(ldflags: "-s -w"), "./cmd/diffora"
    else
      bin.install "diffora"
    end
  end

  test do
    # No arguments prints usage and exits 2.
    output = shell_output("#{bin}/diffora 2>&1", 2)
    assert_match "diffora init", output
  end
end
