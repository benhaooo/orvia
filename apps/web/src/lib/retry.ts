/** 断线后重连的等待毫秒数。带随机量，避免服务重启后所有页面同时连上来。 */
export const reconnectDelay = () => 2000 + Math.random() * 3000;
