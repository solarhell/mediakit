export type Lang = "zh" | "en" | "ja";

const LANG_KEY = "mediakit_lang_v1";

export function detectInitialLang(): Lang {
  try {
    const saved = localStorage.getItem(LANG_KEY);
    if (saved === "zh" || saved === "en" || saved === "ja") {
      return saved;
    }
  } catch {
    // ignore storage errors
  }
  const nav = (navigator.language || "").toLowerCase();
  if (nav.startsWith("ja")) return "ja";
  if (nav.startsWith("zh")) return "zh";
  return "en";
}

export function saveLang(lang: Lang): void {
  try {
    localStorage.setItem(LANG_KEY, lang);
  } catch {
    // ignore storage errors
  }
}

export function htmlLangCode(lang: Lang): string {
  switch (lang) {
    case "zh":
      return "zh-CN";
    case "ja":
      return "ja";
    default:
      return "en";
  }
}

const PLATFORM_LABELS: Record<string, Record<Lang, string>> = {
  bilibili: { zh: "B站", en: "Bilibili", ja: "Bilibili" },
  douyin: { zh: "抖音", en: "Douyin", ja: "抖音 (Douyin)" },
  xiaohongshu: { zh: "小红书", en: "Xiaohongshu", ja: "小紅書 (RED)" },
  kuaishou: { zh: "快手", en: "Kuaishou", ja: "快手" },
  weibo: { zh: "微博", en: "Weibo", ja: "Weibo" },
  wechat: { zh: "微信公众号", en: "WeChat", ja: "WeChat" },
  tiktok: { zh: "TikTok", en: "TikTok", ja: "TikTok" },
  x: { zh: "X (Twitter)", en: "X / Twitter", ja: "X (Twitter)" },
  instagram: { zh: "Instagram", en: "Instagram", ja: "Instagram" },
  threads: { zh: "Threads", en: "Threads", ja: "Threads" },
  telegram: { zh: "Telegram", en: "Telegram", ja: "Telegram" },
  youtube: { zh: "YouTube", en: "YouTube", ja: "YouTube" },
  generic: { zh: "更多站点", en: "More Sites", ja: "その他サイト" }
};

export function platformLabel(id: string, lang: Lang, fallback?: string): string {
  const entry = PLATFORM_LABELS[id.toLowerCase()];
  if (entry) return entry[lang];
  return fallback || id;
}

export function formatRelativeTime(ts: number, lang: Lang): string {
  const diffSec = Math.max(0, Math.floor((Date.now() - ts) / 1000));
  if (diffSec < 60) {
    return lang === "zh" ? "刚刚" : lang === "ja" ? "たった今" : "just now";
  }
  const mins = Math.floor(diffSec / 60);
  if (mins < 60) {
    return lang === "zh" ? `${mins} 分钟前` : lang === "ja" ? `${mins}分前` : `${mins}m ago`;
  }
  const hours = Math.floor(mins / 60);
  if (hours < 24) {
    return lang === "zh" ? `${hours} 小时前` : lang === "ja" ? `${hours}時間前` : `${hours}h ago`;
  }
  const days = Math.floor(hours / 24);
  if (days < 30) {
    return lang === "zh" ? `${days} 天前` : lang === "ja" ? `${days}日前` : `${days}d ago`;
  }
  const d = new Date(ts);
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
}

export const I18N = {
  zh: {
    eyebrow: "免费 · 免登录 · 无水印",
    headline: "全平台高清视频与图集保存工具",
    subtitle: "粘贴公开分享链接或口令文案，秒级解析原画视频、音频与高清图片，打开即用。",
    placeholder: "粘贴 B站、抖音、小红书、快手、微博、TikTok、X、Instagram、Threads、Telegram 链接...",
    paste: "粘贴",
    clear: "清空",
    parse: "立即解析",
    parsing: "解析中...",
    download: "下载",
    copy: "复制链接",
    copied: "已复制",
    preview: "在线预览",
    hidePreview: "收起预览",
    gallery: "高清图集",
    openAll: "打开全部图片",
    parts: "选集",
    supported: "支持平台",
    duration: "时长",
    historyTitle: "我的解析记录",
    historyNote: "所有记录仅保存在当前浏览器本地，由你自主管理",
    historyAll: "全部",
    historyPinned: "收藏",
    historySearch: "搜索标题、作者或平台...",
    historyExport: "导出 JSON",
    historyClear: "清空全部",
    historyConfirmClear: "确认清空所有本地记录吗？",
    historyShowAll: (n: number) => `展开全部（共 ${n} 条）`,
    historyCollapse: "收起列表",
    historyPin: "收藏置顶",
    historyUnpin: "取消收藏",
    historyCopyUrl: "复制原链",
    historyDelete: "删除",
    historyEmptyFilter: "没有匹配的记录",
    historyImagesCount: (n: number) => `${n} 张图`,
    historyTracksCount: (n: number) => `${n} 个文件`,
    statsLine: (total: string, today: string) => `已累计完成 ${total} 次解析 · 今日 ${today} 次`,
    features: [
      { title: "无水印原画", desc: "自动提取高清无水印视频、原声音乐与无损图集" },
      { title: "即贴即下", desc: "支持直接粘贴 App 分享口令，无需注册登录或安装插件" },
      { title: "多端通用", desc: "手机与电脑浏览器均可在线预览播放、一键保存" }
    ],
    faqTitle: "常见问题",
    faqs: [
      {
        q: "支持哪些内容格式？",
        a: "支持主流社交与短视频平台的公开视频（MP4）、背景音乐/音频（MP3/M4A）以及高清图文画廊，自动提取最高可用画质。"
      },
      {
        q: "需要注册账号或安装浏览器插件吗？",
        a: "完全不需要。直接把 App 里的分享口令或网页链接粘贴进输入框即可，手机和电脑浏览器都能直接使用。"
      },
      {
        q: "为什么个别链接提示无法解析？",
        a: "私密作品、仅粉丝可见内容或已被作者删除的作品无法公开解析；如果遇到短时网络波动，稍后重试即可。"
      },
      {
        q: "下载的文件和解析记录会上传保存吗？",
        a: "不会。我们不存储任何用户下载的音视频文件，您的解析历史也完全保存在当前浏览器本地，可随时导出或删除。"
      }
    ],
    footer: { privacy: "隐私政策", terms: "服务条款", dmca: "版权声明 (DMCA)" }
  },
  en: {
    eyebrow: "Free · No Login · Watermark-Free",
    headline: "Save HD Videos, Audio & Galleries",
    subtitle: "Paste any publicly shared link or copy text to save original-quality media in seconds.",
    placeholder: "Paste a link from Bilibili, Douyin, Xiaohongshu, TikTok, X, Instagram, Threads, Telegram...",
    paste: "Paste",
    clear: "Clear",
    parse: "Parse",
    parsing: "Parsing...",
    download: "Download",
    copy: "Copy Link",
    copied: "Copied",
    preview: "Preview",
    hidePreview: "Hide Preview",
    gallery: "Image Gallery",
    openAll: "Open All Images",
    parts: "Parts",
    supported: "Supported Platforms",
    duration: "Duration",
    historyTitle: "My Parse History",
    historyNote: "Stored locally in this browser only — fully under your control",
    historyAll: "All",
    historyPinned: "Pinned",
    historySearch: "Filter by title, author, or site...",
    historyExport: "Export JSON",
    historyClear: "Clear All",
    historyConfirmClear: "Clear all locally saved records?",
    historyShowAll: (n: number) => `Show all (${n})`,
    historyCollapse: "Show less",
    historyPin: "Pin",
    historyUnpin: "Unpin",
    historyCopyUrl: "Copy URL",
    historyDelete: "Delete",
    historyEmptyFilter: "No matching records",
    historyImagesCount: (n: number) => `${n} images`,
    historyTracksCount: (n: number) => `${n} files`,
    statsLine: (total: string, today: string) => `${total} parses served · ${today} today`,
    features: [
      { title: "Original Quality", desc: "Save watermark-free HD videos, audio tracks, and full galleries" },
      { title: "Paste & Go", desc: "Works with raw URLs or share copy — no account or extension required" },
      { title: "Every Device", desc: "Preview and download smoothly on desktop and mobile browsers" }
    ],
    faqTitle: "FAQ",
    faqs: [
      {
        q: "What formats are supported?",
        a: "Public videos (MP4), audio tracks (MP3/M4A), and full-resolution image galleries across major social platforms."
      },
      {
        q: "Do I need an account or browser extension?",
        a: "No. Paste the link or app share copy directly in your mobile or desktop browser."
      },
      {
        q: "Why did a link fail to parse?",
        a: "Private, login-only, or deleted posts cannot be accessed. For temporary network hiccups, simply try again."
      },
      {
        q: "Are downloaded files or history uploaded to your servers?",
        a: "Never. No media files are archived on our servers, and your parse history stays strictly inside your own browser."
      }
    ],
    footer: { privacy: "Privacy Policy", terms: "Terms", dmca: "DMCA" }
  },
  ja: {
    eyebrow: "無料 · ログイン不要 · 透かしなし",
    headline: "高画質動画・音声・画像を一括保存",
    subtitle: "公開リンクや共有テキストを貼り付けるだけで、高画質動画・音声・画像を数秒で抽出して保存できます。",
    placeholder: "Bilibili・TikTok・X・Instagram・Threads・Telegram・小紅書などのリンクを貼り付け...",
    paste: "貼り付け",
    clear: "クリア",
    parse: "解析する",
    parsing: "解析中...",
    download: "ダウンロード",
    copy: "リンクをコピー",
    copied: "コピー済み",
    preview: "プレビュー",
    hidePreview: "プレビューを閉じる",
    gallery: "画像ギャラリー",
    openAll: "すべての画像を開く",
    parts: "パート選択",
    supported: "対応サイト",
    duration: "再生時間",
    historyTitle: "解析履歴",
    historyNote: "履歴はこのブラウザ内のみに保存され、いつでも管理・削除できます",
    historyAll: "すべて",
    historyPinned: "お気に入り",
    historySearch: "タイトル・投稿者・サイトで検索...",
    historyExport: "JSON書出し",
    historyClear: "すべて削除",
    historyConfirmClear: "保存されているすべてのローカル履歴を削除しますか？",
    historyShowAll: (n: number) => `すべて表示（全 ${n} 件）`,
    historyCollapse: "折りたたむ",
    historyPin: "ピン留め",
    historyUnpin: "ピン解除",
    historyCopyUrl: "元URLをコピー",
    historyDelete: "削除",
    historyEmptyFilter: "一致する履歴がありません",
    historyImagesCount: (n: number) => `画像 ${n} 枚`,
    historyTracksCount: (n: number) => `${n} ファイル`,
    statsLine: (total: string, today: string) => `累計 ${total} 件を解析 · 本日 ${today} 件`,
    features: [
      { title: "高画質・透かしなし", desc: "透かしなしの高画質動画、音声トラック、オリジナル解像度の画像を抽出" },
      { title: "貼るだけですぐ保存", desc: "会員登録やブラウザ拡張機能は一切不要。アプリの共有テキストもそのまま対応" },
      { title: "マルチデバイス対応", desc: "スマホ・PC どちらのブラウザでもオンライン再生とワンタップ保存が可能" }
    ],
    faqTitle: "よくある質問",
    faqs: [
      {
        q: "どのフォーマットに対応していますか？",
        a: "主要 SNS・動画プラットフォームの公開動画（MP4）、音声（MP3/M4A）、高解像度画像ギャラリーに対応し、利用可能な最高画質を自動抽出します。"
      },
      {
        q: "アカウント登録や拡張機能のインストールは必要ですか？",
        a: "不要です。共有リンクまたはアプリの共有テキストを入力欄に貼り付けるだけで、スマホ・PC からすぐ利用できます。"
      },
      {
        q: "一部のリンクが解析できないのはなぜですか？",
        a: "非公開・フォロワー限定・削除済みの投稿は取得できません。一時的な通信エラーの場合は少し時間を置いて再試行してください。"
      },
      {
        q: "動画ファイルや解析履歴はサーバーに保存されますか？",
        a: "いいえ。ダウンロードするメディアファイルはサーバーに保存せず、解析履歴もご利用のブラウザ内のみに保管されます。"
      }
    ],
    footer: { privacy: "プライバシーポリシー", terms: "利用規約", dmca: "著作権 (DMCA)" }
  }
} as const;
