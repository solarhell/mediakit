import { HlsVideo, type HlsVideoProps } from "@videojs/react/media/hls-video";

export default function HlsVideoElement(props: HlsVideoProps) {
  return <HlsVideo {...props} />;
}
